package desktop

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/plugins/permissionflow"
)

func framework(name string) uintptr {
	h, e := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if e != nil {
		panic(e)
	}
	return h
}

var (
	cf         = framework("CoreFoundation")
	ax         = framework("ApplicationServices")
	core       = framework("CoreAudio")
	audio      = framework("AudioToolbox")
	makeString func(uintptr, string, uint32) uintptr
	release    func(uintptr)
	strLen     func(uintptr) int
	getStr     func(uintptr, *byte, int, uint32) bool
	hash       func(uintptr) uintptr
	systemWide func() uintptr
	attr       func(uintptr, uintptr, *uintptr) int32
	pidOf      func(uintptr, *int32) int32
	rangeOf    func(uintptr, int32, *[2]int64) bool
	keyState   func(int32, uint16) bool
	keyEvent   func(uintptr, uint16, bool) uintptr
	setFlags   func(uintptr, uint64)
	postEvent  func(uint32, uintptr)
)

const utf8Encoding = 0x08000100

func init() {
	for name, f := range map[string]any{"CFStringCreateWithCString": &makeString, "CFRelease": &release, "CFStringGetLength": &strLen, "CFStringGetCString": &getStr, "CFHash": &hash} {
		purego.RegisterLibFunc(f, cf, name)
	}
	for name, f := range map[string]any{"AXUIElementCreateSystemWide": &systemWide, "AXUIElementCopyAttributeValue": &attr, "AXUIElementGetPid": &pidOf, "AXValueGetValue": &rangeOf, "CGEventSourceKeyState": &keyState, "CGEventCreateKeyboardEvent": &keyEvent, "CGEventSetFlags": &setFlags, "CGEventPost": &postEvent} {
		purego.RegisterLibFunc(f, ax, name)
	}
}
func asString(s uintptr) string {
	if s == 0 {
		return ""
	}
	b := make([]byte, 4*strLen(s)+1)
	if !getStr(s, &b[0], len(b), utf8Encoding) {
		return ""
	}
	return strings.TrimRight(string(b), "\x00")
}
func readAttr(obj uintptr, name string) uintptr {
	key := makeString(0, name, utf8Encoding)
	defer release(key)
	var v uintptr
	if attr(obj, key, &v) != 0 {
		return 0
	}
	return v
}
func focus(selection bool) target {
	if !permissionflow.Allowed(permissionflow.Accessibility) {
		return target{blocked: true}
	}
	root := systemWide()
	defer release(root)
	el := readAttr(root, "AXFocusedUIElement")
	if el == 0 {
		return target{}
	}
	defer release(el)
	sub := readAttr(el, "AXSubrole")
	if sub != 0 {
		defer release(sub)
		if strings.Contains(asString(sub), "Secure") {
			return target{blocked: true}
		}
	}
	r := readAttr(el, "AXSelectedTextRange")
	if r == 0 {
		return target{}
	}
	defer release(r)
	var pid int32
	var bounds [2]int64
	if pidOf(el, &pid) != 0 || !rangeOf(r, 4, &bounds) || bounds[0] < 0 || bounds[1] < 0 {
		return target{}
	}
	t := target{id: fmt.Sprintf("%d/%d", pid, hash(el)), offset: bounds[0], length: bounds[1], has: bounds[1] > 0}
	if selection && t.has {
		s := readAttr(el, "AXSelectedText")
		if s == 0 {
			return target{blocked: true}
		}
		defer release(s)
		t.text = asString(s)
		if t.text == "" {
			return target{blocked: true}
		}
	}
	return t
}
func pasteKeys() {
	for _, down := range []bool{true, false} {
		ev := keyEvent(0, 9, down)
		if ev == 0 {
			return
		}
		setFlags(ev, 1<<20)
		postEvent(0, ev)
		release(ev)
	}
}
func down(k string) bool {
	keys := map[string]uint16{"Space": 49, "Escape": 53, "F1": 122, "F2": 120, "F3": 99, "F4": 118, "F5": 96, "F6": 97, "F7": 98, "F8": 100, "F9": 101, "F10": 109, "F11": 103, "F12": 111, "F13": 105, "F14": 107, "F15": 113, "F16": 106, "F17": 64, "F18": 79, "F19": 80, "F20": 90}
	if len(k) == 1 {
		for i, s := range strings.Split("A S D F H G Z X C V _ B Q W E R Y T 1 2 3 4 6 5 = 9 7 - 8 0 ] O U [ I P _ L J ' K ; _ , / N M .", " ") {
			if strings.EqualFold(s, k) {
				return keyState(1, uint16(i))
			}
		}
	}
	code, ok := keys[k]
	return ok && keyState(1, code)
}
func permissions() error {
	for _, kind := range []permissionflow.Permission{permissionflow.Microphone, permissionflow.Accessibility, permissionflow.InputMonitoring} {
		if !permissionflow.Allowed(kind) {
			permissionflow.Request(context.Background(), kind)
			if !permissionflow.Allowed(kind) {
				permissionflow.OpenSettings(kind)
				return errors.New("请授权后重新启动 · " + kind.Title())
			}
		}
	}
	return nil
}

type audioFormat struct {
	Rate                                                                       float64
	ID, Flags, PacketBytes, PacketFrames, FrameBytes, Channels, Bits, Reserved uint32
}
type queueBuffer struct {
	Capacity uint32
	Data     unsafe.Pointer
	Size     uint32
}

var (
	newInput      func(*audioFormat, uintptr, uintptr, uintptr, uintptr, uint32, *uintptr) int32
	allocate      func(uintptr, uint32, *uintptr) int32
	enqueue       func(uintptr, uintptr, uint32, uintptr) int32
	startInput    func(uintptr, uintptr) int32
	dispose       func(uintptr, bool) int32
	setProperty   func(uintptr, uint32, unsafe.Pointer, uint32) int32
	getSize       func(uint32, *[3]uint32, uint32, uintptr, *uint32) int32
	getProperty   func(uint32, *[3]uint32, uint32, uintptr, *uint32, unsafe.Pointer) int32
	streams       sync.Map
	inputCallback uintptr
)

func tag(s string) uint32 { return binary.BigEndian.Uint32([]byte(s)) }
func init() {
	for name, f := range map[string]any{"AudioQueueNewInput": &newInput, "AudioQueueAllocateBuffer": &allocate, "AudioQueueEnqueueBuffer": &enqueue, "AudioQueueStart": &startInput, "AudioQueueDispose": &dispose, "AudioQueueSetProperty": &setProperty} {
		purego.RegisterLibFunc(f, audio, name)
	}
	purego.RegisterLibFunc(&getSize, core, "AudioObjectGetPropertyDataSize")
	purego.RegisterLibFunc(&getProperty, core, "AudioObjectGetPropertyData")
	inputCallback = purego.NewCallback(func(_ uintptr, q uintptr, ptr unsafe.Pointer, _ uintptr, _ uint32, _ uintptr) {
		if fn, ok := streams.Load(q); ok {
			b := (*queueBuffer)(ptr)
			if b.Size > 0 && b.Size <= b.Capacity {
				fn.(func([]byte))(append([]byte(nil), unsafe.Slice((*byte)(b.Data), b.Size)...))
			}
			enqueue(q, uintptr(ptr), 0, 0)
		}
	})
}
func devices() map[string]string {
	m := map[string]string{"系统默认": ""}
	addr := [3]uint32{tag("dev#"), tag("glob"), 0}
	var n uint32
	if getSize(1, &addr, 0, 0, &n) != 0 || n < 4 {
		return m
	}
	ids := make([]uint32, n/4)
	if getProperty(1, &addr, 0, 0, &n, unsafe.Pointer(&ids[0])) != 0 {
		return m
	}
	for _, id := range ids {
		a := [3]uint32{tag("stm#"), tag("inpt"), 0}
		if getSize(id, &a, 0, 0, &n) != 0 || n == 0 {
			continue
		}
		read := func(name string) string {
			prop := [3]uint32{tag(name), tag("glob"), 0}
			var x uintptr
			size := uint32(8)
			if getProperty(id, &prop, 0, 0, &size, unsafe.Pointer(&x)) != 0 || x == 0 {
				return ""
			}
			defer release(x)
			return asString(x)
		}
		if name, uid := read("lnam"), read("uid "); name != "" && uid != "" {
			m[name] = uid
		}
	}
	return m
}
func microphone(device string, receive func([]byte)) (func(), error) {
	f := audioFormat{16000, tag("lpcm"), 12, 2, 1, 2, 1, 16, 0}
	var q uintptr
	if e := newInput(&f, inputCallback, 0, 0, 0, 0, &q); e != 0 {
		return nil, fmt.Errorf("AudioQueueNewInput %d", e)
	}
	streams.Store(q, receive)
	stop := sync.OnceFunc(func() { streams.Delete(q); dispose(q, true) })
	if device != "" {
		uid := makeString(0, device, utf8Encoding)
		defer release(uid)
		if setProperty(q, tag("aqcd"), unsafe.Pointer(&uid), 8) != 0 {
			stop()
			return nil, errors.New("所选麦克风不可用")
		}
	}
	for range 4 {
		var b uintptr
		if allocate(q, 1600, &b) != 0 || enqueue(q, b, 0, 0) != 0 {
			stop()
			return nil, errors.New("音频缓冲区不可用")
		}
	}
	if e := startInput(q, 0); e != 0 {
		stop()
		return nil, fmt.Errorf("AudioQueueStart %d", e)
	}
	return stop, nil
}
