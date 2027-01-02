#define NOMINMAX
#include <windows.h>
#include <commctrl.h>
#include <shellapi.h>
#include <UIAutomation.h>
#include <wrl/client.h>
#include <string>
#include <vector>
#include <cstring>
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

static LRESULT CALLBACK WindowProc(HWND h,UINT msg,WPARAM w,LPARAM l,UINT_PTR, DWORD_PTR) {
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
    wchar_t exe[MAX_PATH]{};
    DWORD n=GetModuleFileNameW(nullptr,exe,MAX_PATH);
    if(n>0 && n<MAX_PATH)ExtractIconExW(exe,0,nullptr,&tray.hIcon,1);
    if(!tray.hIcon)tray.hIcon=CopyIcon(LoadIconW(nullptr,IDI_APPLICATION));
    wcscpy_s(tray.szTip,L"Say It");
    return Shell_NotifyIconW(NIM_ADD,&tray);
}
API void destroyTray(){
    Shell_NotifyIconW(NIM_DELETE,&tray);
    if(tray.hIcon){DestroyIcon(tray.hIcon);tray.hIcon=nullptr;}
    RemoveWindowSubclass(owner,WindowProc,1);
    pasteAnchor.Reset();selected.Reset();original.Reset();automation.Reset();
}
#include "../Recognition.h"
