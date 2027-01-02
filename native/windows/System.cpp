#define NOMINMAX
#include <windows.h>
#include <commctrl.h>
#include <shellapi.h>
#include <UIAutomation.h>
#include <wrl/client.h>
#include <string>
#include <vector>
#include <cstring>
#include <cwchar>
#include "QQPlaceholder.h"
#include "GraveChord.h"
#pragma comment(lib,"user32")
#pragma comment(lib,"ole32")
#pragma comment(lib,"oleaut32")
#pragma comment(lib,"comctl32")
#pragma comment(lib,"shell32")
#pragma comment(lib,"uiautomationcore")
using Microsoft::WRL::ComPtr;
#define API extern "C" __declspec(dllexport)
static ComPtr<IUIAutomationElement> original;
static ComPtr<IUIAutomationTextRange> selected;
static ComPtr<IUIAutomationTextRange> pasteAnchor;
static bool atBeginning;
static ComPtr<IUIAutomation> automation;
static std::wstring before;
static DWORD sequence = 0;
static bool emptyBefore;
static HWND owner;
static NOTIFYICONDATAW tray{sizeof(tray)};
using Command = void(*)(int);
static Command dispatch;
static constexpr UINT iconEvent = WM_APP+41;

static bool readRange(IUIAutomationElement* el, ComPtr<IUIAutomationTextRange>& range) {
    ComPtr<IUIAutomationTextPattern> pattern;
    ComPtr<IUIAutomationTextRangeArray> ranges;
    int count=0;
    return SUCCEEDED(el->GetCurrentPatternAs(UIA_TextPatternId,IID_PPV_ARGS(&pattern))) && pattern &&
        SUCCEEDED(pattern->GetSelection(&ranges)) && ranges && SUCCEEDED(ranges->get_Length(&count)) &&
        count==1 && SUCCEEDED(ranges->GetElement(0,&range)) && range;
}

struct QQEditor {
    IUIAutomationElement* field;
    IUIAutomationTextRange* range;

    bool focusedQQ() const {
        DWORD foreground=0;
        GetWindowThreadProcessId(GetForegroundWindow(), &foreground);
        int pid=0;
        CONTROLTYPEID type=0;
        BOOL focused=FALSE,enabled=FALSE,hidden=TRUE;
        if(!foreground || FAILED(field->get_CurrentProcessId(&pid)) || DWORD(pid)!=foreground ||
           FAILED(field->get_CurrentControlType(&type)) || (type!=UIA_EditControlTypeId && type!=UIA_DocumentControlTypeId) ||
           FAILED(field->get_CurrentHasKeyboardFocus(&focused)) || !focused ||
           FAILED(field->get_CurrentIsEnabled(&enabled)) || !enabled ||
           FAILED(field->get_CurrentIsOffscreen(&hidden)) || hidden)return false;
        HANDLE process=OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION,FALSE,foreground);
        if(!process)return false;
        wchar_t path[1024];
        DWORD size=1024;
        BOOL found=QueryFullProcessImageNameW(process,0,path,&size);
        CloseHandle(process);
        if(!found)return false;
        auto name=std::wcsrchr(path,L'\\');
        return name && _wcsicmp(name+1,L"QQ.exe")==0;
    }

    bool wholeDocument() const {
        ComPtr<IUIAutomationTextPattern> pattern;
        ComPtr<IUIAutomationTextRange> document;
        BOOL equal=FALSE;
        return SUCCEEDED(field->GetCurrentPatternAs(UIA_TextPatternId,IID_PPV_ARGS(&pattern))) && pattern &&
            SUCCEEDED(pattern->get_DocumentRange(&document)) && document &&
            SUCCEEDED(range->Compare(document.Get(),&equal)) && equal;
    }

    bool singleMarker() const {
        BSTR value=nullptr;
        if(FAILED(range->GetText(2,&value)) || !value)return false;
        bool marker=qq::singleMarker(value,SysStringLen(value));
        SysFreeString(value);
        return marker;
    }

    bool noAttachment() const {
        ComPtr<IUIAutomationElementArray> children;
        int n=0;
        if(FAILED(range->GetChildren(&children)) || !children || FAILED(children->get_Length(&n)))return false;
        if(n==0)return true;
        ComPtr<IUIAutomationElement> group,child;
        ComPtr<IUIAutomationTreeWalker> walker;
        CONTROLTYPEID type=0;
        return n==1 && SUCCEEDED(children->GetElement(0,&group)) && group &&
            SUCCEEDED(group->get_CurrentControlType(&type)) && type==UIA_GroupControlTypeId &&
            SUCCEEDED(automation->get_RawViewWalker(&walker)) && walker &&
            SUCCEEDED(walker->GetFirstChildElement(group.Get(),&child)) && !child;
    }

    bool zeroSizeRange() const {
        SAFEARRAY* bounds=nullptr;
        if(FAILED(range->GetBoundingRectangles(&bounds)) || !bounds)return false;
        bool empty=false;
        if(SafeArrayGetDim(bounds)==1 && SafeArrayGetElemsize(bounds)==sizeof(double)){
            const auto n=bounds->rgsabound[0].cElements;
            void* data=nullptr;
            if(n==0)empty=true;
            else if(SUCCEEDED(SafeArrayAccessData(bounds,&data))){
                empty=qq::zeroSize(static_cast<double*>(data),n);
                SafeArrayUnaccessData(bounds);
            }
        }
        SafeArrayDestroy(bounds);
        return empty;
    }
};

// Anchor one character before the paste. A range at the caret can move with inserted text.
static void markPaste(IUIAutomationTextRange* range) {
    pasteAnchor.Reset();
    ComPtr<IUIAutomationTextRange> anchor;
    int moved=0;
    if(FAILED(range->Clone(&anchor))||!anchor||
       FAILED(anchor->MoveEndpointByUnit(TextPatternRangeEndpoint_Start,TextUnit_Character,-1,&moved)))return;
    atBeginning=moved==0;
    pasteAnchor=anchor;
}

// Compare endpoints only. Never read the field to check whether it accepted the paste.
static int verifyPaste(IUIAutomationElement* el,IUIAutomationTextRange* caret,int expectedChars) {
    if(!pasteAnchor||expectedChars<=0)return 0;
    ComPtr<IUIAutomationTextRange> anchor;
    if(atBeginning){
        ComPtr<IUIAutomationTextPattern> pattern;
        if(FAILED(el->GetCurrentPatternAs(UIA_TextPatternId,IID_PPV_ARGS(&pattern)))||!pattern||
           FAILED(pattern->get_DocumentRange(&anchor))||!anchor)return 0;
    }else{
        if(FAILED(pasteAnchor->Clone(&anchor))||!anchor)return 0;
        expectedChars++;
    }
    int moved=0,comparison=0;
    if(FAILED(anchor->MoveEndpointByUnit(TextPatternRangeEndpoint_Start,TextUnit_Character,expectedChars,&moved))||
       FAILED(anchor->CompareEndpoints(TextPatternRangeEndpoint_Start,caret,TextPatternRangeEndpoint_Start,&comparison)))return 0;
    return moved==expectedChars && comparison==0 ? 1:2;
}

API int focusTarget(int mode,wchar_t* text,int capacity,int expectedChars) {
    if(!automation && FAILED(CoCreateInstance(CLSID_CUIAutomation,nullptr,CLSCTX_INPROC_SERVER,IID_PPV_ARGS(&automation))))return -1;
    ComPtr<IUIAutomationElement> el;
    BOOL password=TRUE;
    if(FAILED(automation->GetFocusedElement(&el))||!el||FAILED(el->get_CurrentIsPassword(&password))||password)return -1;
    ComPtr<IUIAutomationTextRange> range;
    if(!readRange(el.Get(),range)) return 0;
    int ends=0;
    if(FAILED(range->CompareEndpoints(TextPatternRangeEndpoint_Start,range.Get(),TextPatternRangeEndpoint_End,&ends)))return -1;
    if(ends!=0 && mode!=3){
        QQEditor editor{el.Get(),range.Get()};
        if(qq::emptyLine(editor)){
            // Collapse a private range. Never select text or move the user's caret.
            ComPtr<IUIAutomationTextRange> caret;
            if(FAILED(range->Clone(&caret)) || !caret ||
               FAILED(caret->MoveEndpointByRange(TextPatternRangeEndpoint_End,range.Get(),TextPatternRangeEndpoint_Start)))return 0;
            range=caret;
            ends=0;
        }
    }
    if(mode==0||mode==1){
        original=el;selected=range;pasteAnchor.Reset();
        if(mode==0&&ends!=0){
            BSTR content=nullptr;
            if(FAILED(range->GetText(capacity-1,&content))||!content)return -1;
            auto length=SysStringLen(content);
            bool valid=length>0 && length<static_cast<unsigned>(capacity-1) && length==wcslen(content);
            if(valid)wcscpy_s(text,capacity,content);
            SysFreeString(content);
            if(!valid)return -1;
        }
    }else {
        BOOL same=FALSE;
        if(!original||!selected||FAILED(automation->CompareElements(el.Get(),original.Get(),&same))||!same)return 0;
        if(mode==3)return ends==0 ? verifyPaste(el.Get(),range.Get(),expectedChars):2;
        if(mode==2){
            if(FAILED(range->Compare(selected.Get(),&same))||!same)return 0;
            if(ends!=0){
                BSTR content=nullptr;
                if(FAILED(range->GetText(capacity-1,&content))||!content)return 0;
                bool equal=wcscmp(text,content)==0;
                SysFreeString(content);
                if(!equal)return 0;
            }
            markPaste(range.Get());
        }
    }
    return ends==0?1:2;
}

static bool putText(const wchar_t* text){
    const size_t n=(wcslen(text)+1)*sizeof(wchar_t);
    HGLOBAL mem=GlobalAlloc(GMEM_MOVEABLE,n);
    if(!mem)return false;
    auto p=GlobalLock(mem);
    if(!p){GlobalFree(mem);return false;}
    memcpy(p,text,n);
    GlobalUnlock(mem);
    if(EmptyClipboard()&&SetClipboardData(CF_UNICODETEXT,mem))return true;
    GlobalFree(mem);return false;
}
API int clipboardText(int mode,const wchar_t* text){
    // A posted paste can succeed without a readable caret. Leave our text in place without writing again.
    if(mode==3){
        const bool current=sequence && GetClipboardSequenceNumber()==sequence;
        sequence=0;before.clear();
        return current;
    }
    if(!OpenClipboard(owner))return 0;
    struct Guard {~Guard(){CloseClipboard();}} guard;
    if(mode==2){
        if(sequence && GetClipboardSequenceNumber()==sequence){
            if(emptyBefore)EmptyClipboard();else putText(before.c_str());
        }
        sequence=0;before.clear();return 1;
    }
    if(mode==1)return putText(text);
    if(sequence)return 0;
    emptyBefore=CountClipboardFormats()==0;
    if(!emptyBefore){
        for(UINT type=EnumClipboardFormats(0);type;type=EnumClipboardFormats(type))
            if(type!=CF_UNICODETEXT&&type!=CF_TEXT&&type!=CF_LOCALE&&type!=CF_OEMTEXT)return 0;
        auto data=GetClipboardData(CF_UNICODETEXT);
        if(!data)return 0;
        auto p=static_cast<wchar_t*>(GlobalLock(data));
        if(!p)return 0;
        before=p;GlobalUnlock(data);
    }
    if(!putText(text))return 0;
    sequence=GetClipboardSequenceNumber();
    INPUT keys[4]{};
    for(int i=0;i<4;i++){keys[i].type=INPUT_KEYBOARD;keys[i].ki.wVk=(i==0||i==3)?VK_CONTROL:'V';if(i>=2)keys[i].ki.dwFlags=KEYEVENTF_KEYUP;}
    if(SendInput(4,keys,sizeof(INPUT))==4)return 1;
    if(emptyBefore)EmptyClipboard();else putText(before.c_str());
    sequence=0;before.clear();
    return 0;
}

static HHOOK chordHook;
static GraveChord chord;
static int chordCommand;
static constexpr UINT chordEvent=WM_APP+42;

static LRESULT CALLBACK ChordProc(int code,WPARAM message,LPARAM data) {
    if(code!=HC_ACTION)return CallNextHookEx(nullptr,code,message,data);
    const auto& event=*reinterpret_cast<KBDLLHOOKSTRUCT*>(data);
    if(event.flags & LLKHF_INJECTED)return CallNextHookEx(nullptr,code,message,data);
    using Key=GraveChord::Key;
    using Event=GraveChord::Event;
    const auto key=event.scanCode==0x29 ? Key::grave : event.scanCode==0x02 ? Key::one : Key::other;
    if(!chord.pending && key!=Key::grave && !chord.oneHeld)return CallNextHookEx(nullptr,code,message,data);
    const bool down=message==WM_KEYDOWN||message==WM_SYSKEYDOWN;
    const bool modified=(GetAsyncKeyState(VK_SHIFT)|GetAsyncKeyState(VK_CONTROL)|GetAsyncKeyState(VK_MENU)|
        GetAsyncKeyState(VK_LWIN)|GetAsyncKeyState(VK_RWIN))&0x8000;
    auto result=chord.route(key,down,modified,down && key!=Key::other && GetAsyncKeyState(event.vkCode)<0);
    if(result==Event::start)PostMessageW(owner,chordEvent,chordCommand,0);
    if(result==Event::release && chordCommand==10)PostMessageW(owner,chordEvent,12,0);
    if(result==Event::replay || result==Event::replayAndPass){
        INPUT pair[2]{};
        for(int i=0;i<2;i++){
            pair[i].type=INPUT_KEYBOARD;
            pair[i].ki.wScan=0x29;
            pair[i].ki.dwFlags=KEYEVENTF_SCANCODE|(i?KEYEVENTF_KEYUP:0);
        }
        SendInput(2,pair,sizeof(INPUT));
    }
    if(result==Event::pass || result==Event::replayAndPass)return CallNextHookEx(nullptr,code,message,data);
    return 1;
}

API int bindGrave(int command) {
    if(chordHook)UnhookWindowsHookEx(chordHook);
    chordHook=nullptr;
    chord={};
    chordCommand=command;
    if(!command)return 1;
    if(!owner || !dispatch)return 0;
    HMODULE module=nullptr;
    if(!GetModuleHandleExW(GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS|GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT,
        reinterpret_cast<LPCWSTR>(&ChordProc),&module))return 0;
    chordHook=SetWindowsHookExW(WH_KEYBOARD_LL,ChordProc,module,0);
    return chordHook!=nullptr;
}

static LRESULT CALLBACK WindowProc(HWND h,UINT msg,WPARAM w,LPARAM l,UINT_PTR, DWORD_PTR) {
    if(msg==chordEvent && chordHook){dispatch(int(w));return 0;}
    if(msg==WM_HOTKEY){dispatch(int(w));return 0;}
    if(msg==iconEvent){
        if(l==WM_LBUTTONUP)dispatch(1);
        if(l==WM_RBUTTONUP){
            HMENU m=CreatePopupMenu();
            AppendMenuW(m,MF_STRING,1,L"打开 Say It");
            AppendMenuW(m,MF_STRING,2,L"暂停或启用快捷键");
            AppendMenuW(m,MF_STRING,3,L"粘贴上次听写");
            AppendMenuW(m,MF_SEPARATOR,0,nullptr);
            AppendMenuW(m,MF_STRING,4,L"退出 Say It");
            POINT p;GetCursorPos(&p);SetForegroundWindow(h);
            auto command=TrackPopupMenu(m,TPM_RETURNCMD|TPM_RIGHTBUTTON,p.x,p.y,0,h,nullptr);
            DestroyMenu(m);if(command)dispatch(command);
        }
        return 0;
    }
    return DefSubclassProc(h,msg,w,l);
}
API int initTray(HWND hwnd,Command callback){
    owner=hwnd;dispatch=callback;
    if(!SetWindowSubclass(hwnd,WindowProc,1,0))return 0;
    tray.hWnd=hwnd;tray.uID=1;tray.uCallbackMessage=iconEvent;
    tray.uFlags=NIF_ICON|NIF_TIP|NIF_MESSAGE;
    wchar_t exe[32768]{};
    DWORD n=GetModuleFileNameW(nullptr,exe,32768);
    if(n>0 && n<32768){
        std::wstring path(exe,n);
        path.resize(path.find_last_of(L"\\/")+1);
        path+=L"SayIt.ico";
        auto dpi=GetDpiForWindow(hwnd);
        int side=GetSystemMetricsForDpi(SM_CXSMICON,dpi ? dpi : 96);
        tray.hIcon=static_cast<HICON>(LoadImageW(nullptr,path.c_str(),IMAGE_ICON,side,side,LR_LOADFROMFILE));
        if(!tray.hIcon)ExtractIconExW(exe,0,nullptr,&tray.hIcon,1);
    }
    if(!tray.hIcon)return 0;
    wcscpy_s(tray.szTip,L"Say It");
    return Shell_NotifyIconW(NIM_ADD,&tray);
}
API void destroyTray(){
    bindGrave(0);
    Shell_NotifyIconW(NIM_DELETE,&tray);
    if(tray.hIcon){DestroyIcon(tray.hIcon);tray.hIcon=nullptr;}
    RemoveWindowSubclass(owner,WindowProc,1);
    pasteAnchor.Reset();selected.Reset();original.Reset();automation.Reset();
}
#include "../Recognition.h"
