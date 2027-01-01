package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var user = windows.NewLazySystemDLL("user32.dll")
var media = windows.NewLazySystemDLL("winmm.dll")

func permissions() error { return nil }
func down(k string) bool {
	var vk int
	switch k {
	case "Space":
		vk = 32
	case "Escape":
		vk = 27
	default:
		if strings.HasPrefix(k, "F") && len(k) > 1 {
			n, _ := strconv.Atoi(k[1:])
			vk = 111 + n
		} else if len(k) == 1 {
			vk = int(k[0])
		} else {
			return false
		}
	}
	v, _, _ := user.NewProc("GetAsyncKeyState").Call(uintptr(vk))
	return v&0x8000 != 0
}
func pasteKeys() {
	key := user.NewProc("keybd_event")
	key.Call(17, 0, 0, 0)
	key.Call(86, 0, 0, 0)
	key.Call(86, 0, 2, 0)
	key.Call(17, 0, 2, 0)
}

// Query only the focused element and its selected range. No window text is read.
func focus(selection bool) target {
	script := `$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
$e=[System.Windows.Automation.AutomationElement]::FocusedElement
if(!$e){exit}
if($e.Current.IsPassword){exit 2}
$p=$null
if(!$e.TryGetCurrentPattern([System.Windows.Automation.TextPattern]::Pattern,[ref]$p)){exit}
$r=$p.GetSelection()
if($r.Count -ne 1){exit}
$range=$r[0]
$start=[System.Windows.Automation.Text.TextPatternRangeEndpoint]::Start
$end=[System.Windows.Automation.Text.TextPatternRangeEndpoint]::End
$has=$range.CompareEndpoints($start,$range,$end) -ne 0
$txt=''
if($has -and ` + map[bool]string{true: "$true", false: "$false"}[selection] + `){$txt=$range.GetText(8001)}
@{ID=($e.GetRuntimeId() -join '.');Has=$has;Text=$txt}|ConvertTo-Json -Compress`
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	data, e := cmd.Output()
	if e != nil {
		return target{blocked: true}
	}
	if len(data) == 0 {
		return target{}
	}
	var v struct {
		ID, Text string
		Has      bool
	}
	if json.Unmarshal(data, &v) != nil || selection && v.Has && v.Text == "" {
		return target{blocked: true}
	}
	return target{id: v.ID, text: v.Text, has: v.Has}
}
func devices() map[string]string {
	out := map[string]string{"系统默认": ""}
	count, _, _ := media.NewProc("waveInGetNumDevs").Call()
	for i := uintptr(0); i < count; i++ {
		var caps struct {
			Manufacturer, Product uint16
			Version               uint32
			Name                  [32]uint16
			Formats               uint32
			Channels, Reserved    uint16
		}
		code, _, _ := media.NewProc("waveInGetDevCapsW").Call(i, uintptr(unsafe.Pointer(&caps)), unsafe.Sizeof(caps))
		if code == 0 {
			out[windows.UTF16ToString(caps.Name[:])] = fmt.Sprint(i)
		}
	}
	return out
}

type waveHeader struct {
	data           *byte
	size, recorded uint32
	user           uintptr
	flags, loops   uint32
	next, reserved uintptr
}

func microphone(device string, receive func([]byte)) (func(), error) {
	id := uint32(0xffffffff)
	if device != "" {
		n, _ := strconv.Atoi(device)
		id = uint32(n)
	}
	format := struct {
		Tag, Channels      uint16
		Rate, Avg          uint32
		Block, Bits, Extra uint16
	}{1, 1, 16000, 32000, 2, 16, 0}
	var h uintptr
	code, _, _ := media.NewProc("waveInOpen").Call(uintptr(unsafe.Pointer(&h)), uintptr(id), uintptr(unsafe.Pointer(&format)), 0, 0, 0)
	if code != 0 {
		return nil, errors.New("无法打开麦克风，请检查麦克风权限")
	}
	var headers [6]waveHeader
	var buffers [6][3200]byte
	var pin runtime.Pinner
	pin.Pin(&headers)
	pin.Pin(&buffers)
	call := func(name string, i int) bool {
		v, _, _ := media.NewProc("waveIn"+name).Call(h, uintptr(unsafe.Pointer(&headers[i])), unsafe.Sizeof(headers[i]))
		return v == 0
	}
	cleanup := func() {
		media.NewProc("waveInReset").Call(h)
		for i := range headers {
			call("UnprepareHeader", i)
		}
		media.NewProc("waveInClose").Call(h)
		pin.Unpin()
	}
	for i := range headers {
		headers[i] = waveHeader{data: &buffers[i][0], size: 3200}
		if !call("PrepareHeader", i) || !call("AddBuffer", i) {
			cleanup()
			return nil, errors.New("无法创建录音缓冲区")
		}
	}
	code, _, _ = media.NewProc("waveInStart").Call(h)
	if code != 0 {
		cleanup()
		return nil, errors.New("录音启动失败")
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		defer cleanup()
		t := time.NewTicker(10 * time.Millisecond)
		defer t.Stop()
		i := 0
		for {
			select {
			case <-stop:
				media.NewProc("waveInStop").Call(h)
				for range headers {
					if headers[i].flags&1 == 0 {
						break
					}
					if n := headers[i].recorded; n > 0 {
						receive(append([]byte(nil), buffers[i][:n]...))
					}
					i = (i + 1) % len(headers)
				}
				return
			case <-t.C:
				if headers[i].flags&1 != 0 {
					receive(append([]byte(nil), buffers[i][:headers[i].recorded]...))
					call("AddBuffer", i)
					i = (i + 1) % len(headers)
				}
			}
		}
	}()
	return sync.OnceFunc(func() { close(stop); <-done }), nil
}
