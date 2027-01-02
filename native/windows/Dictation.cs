using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Documents;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Media.Animation;
using Microsoft.UI.Windowing;
using System.Runtime.InteropServices;
using System.Text;
using Windows.Graphics;
using WinRT.Interop;

namespace SayIt;

internal sealed partial class Desktop
{
    private delegate void TrayCommand(int cmd);
    private readonly TrayCommand callback;
    [DllImport("SayItSystem")] static extern int initTray(nint hwnd,TrayCommand command);
    [DllImport("SayItSystem")] static extern void destroyTray();
    [DllImport("SayItSystem",CharSet=CharSet.Unicode,ExactSpelling=true)] static extern int focusTarget(int mode,[In,Out] StringBuilder text,int cap,int expectedChars=0);
    [DllImport("SayItSystem",CharSet=CharSet.Unicode,ExactSpelling=true)] static extern int clipboardText(int mode,string text);
    [DllImport("user32")]static extern short GetAsyncKeyState(int key);
    [DllImport("user32")]static extern bool RegisterHotKey(nint hwnd,int id,uint flags,int key);
    [DllImport("user32")]static extern bool UnregisterHotKey(nint hwnd,int id);
    [DllImport("user32")]static extern bool MessageBeep(uint type);
    [DllImport("user32")]static extern nint GetForegroundWindow();
    [DllImport("user32")]static extern bool SetForegroundWindow(nint hwnd);
    [DllImport("user32")]static extern int GetWindowLongW(nint hwnd,int index);
    [DllImport("user32")]static extern int SetWindowLongW(nint hwnd,int index,int value);
    [DllImport("user32")]static extern bool ReleaseCapture();
    [DllImport("user32")]static extern nint SendMessageW(nint hwnd,int msg,nint w,nint l);
    [DllImport("user32")]static extern uint GetDpiForWindow(nint hwnd);
    private readonly Window overlay=new(){Title="Say It Voice",SystemBackdrop=new DesktopAcrylicBackdrop()};
    private readonly TextBlock stage=Label("");
    private readonly TextBlock transcript=Label("",17);
    private readonly TextBlock selected=Label("");
    private readonly ProgressBar level=new(){Maximum=32768,Width=112};
    private ProgressBar? meter;
    private Audio? audio,test;
    private Session? session;
    private DateTime started,ended,testStarted;
    private int key;
    private uint requiredFlags;
    private static uint Modifiers(){
        uint flags=0;
        if(GetAsyncKeyState(18)<0)flags|=1;
        if(GetAsyncKeyState(17)<0)flags|=2;
        if(GetAsyncKeyState(16)<0)flags|=4;
        if(GetAsyncKeyState(91)<0||GetAsyncKeyState(92)<0)flags|=8;
        return flags;
    }
    private bool pressed,expanded,manual,allowLocal,canRetry,copy,confirmed;
    private string last="",shown="";
    private int target, practiceStart;
    private TextBox? practiceTarget;
    private string practiceBefore="";
    private int CaptureTarget(StringBuilder text, bool read)
    {
        practiceTarget=null;
        if(GetForegroundWindow()!=hwnd)return focusTarget(read?0:1,text,8100);
        if(practice==null || !ReferenceEquals(Microsoft.UI.Xaml.Input.FocusManager.GetFocusedElement(nav.XamlRoot),practice)) return -1;
        practiceTarget=practice;
        practiceStart=practice.SelectionStart;
        practiceBefore=practice.Text;
        if(read)text.Append(practice.SelectedText);
        return practice.SelectionLength==0?1:2;
    }
    private PointInt32? position;
    private int flash;
    private static readonly Dictionary<int,string> keyNames = new(){
        [8]="Backspace",[9]="Tab",[13]="Enter",[27]="Esc",[32]="Space",[33]="PageUp",[34]="PageDown",
        [35]="End",[36]="Home",[37]="Left",[38]="Up",[39]="Right",[40]="Down",[45]="Insert",[46]="Delete",
        [96]="Num0",[97]="Num1",[98]="Num2",[99]="Num3",[100]="Num4",[101]="Num5",[102]="Num6",[103]="Num7",
        [104]="Num8",[105]="Num9",[106]="NumMultiply",[107]="NumAdd",[109]="NumSubtract",[110]="NumDot",[111]="NumDivide",
        [186]=";",[187]="=",[188]=",",[189]="-",[190]=".",[191]="/",[192]="`",[219]="[",[220]="\\",[221]="]",[222]="'",
        [226]="OEM102"
    };
    private const uint GravePrefix=16;
    [DllImport("SayItSystem")] static extern int bindGrave(int command);
    private static (uint flags,int key) ParseKey(string key)
    {
        var parts=key.ToUpperInvariant().Split('+',StringSplitOptions.TrimEntries);
        if(parts.Length==2 && (parts[0]=="~" || parts[0]=="\u0060") && parts[1]=="1")return(GravePrefix,49);
        uint flags=0;
        foreach(var s in parts[..^1])flags|=s switch{"ALT"=>1u,"CTRL"=>2u,"SHIFT"=>4u,"WIN"=>8u,_=>throw new FormatException()};
        string end=parts[^1];
        if(end.StartsWith('F')&&int.TryParse(end.AsSpan(1),out int f)&&f is >=1 and <=20)return(flags,111+f);
        if(flags!=0)foreach(var pair in keyNames)
            if(string.Equals(pair.Value,end,StringComparison.OrdinalIgnoreCase))return(flags,pair.Key);
        if(flags!=0&&end.Length==1&&char.IsAsciiLetterOrDigit(end[0]))return(flags,end[0]);
        throw new FormatException();
    }
    private static string? KeyLabel(int code, uint flags) {
        string? main = code switch {
            >=112 and <=131 => "F"+(code-111),
            _ when flags!=0 && keyNames.ContainsKey(code) => keyNames[code],
            >=48 and <=57 or >=65 and <=90 when flags!=0 => ((char)code).ToString(),
            _ => null
        };
        if(main==null)return null;
        return ((flags&2)!=0?"Ctrl+":"")+((flags&1)!=0?"Alt+":"")+((flags&4)!=0?"Shift+":"")+((flags&8)!=0?"Win+":"")+main;
    }
    private void Shortcut(bool record){
        Add(Label("默认按住左上角波浪键，再按主键区的 1，无需 Shift。松开 1 结束，切换模式再按一次组合结束。支持 F1 到 F20 单键或修饰键加字母、数字、标点等主键。启用后，匹配的按键由 Say It 接收。"));
        var binding=Add(new TextBox{Header="快捷键",Text=record?config.Shortcut:config.Paste});
        var capture=Add(new Button{Content="录入按键"});
        bool listening=false, resume=false;
        void FinishCapture(){
            if(!listening)return;
            listening=false;
            capture.Content="录入按键";
            if(resume&&!Bind())Status("无法恢复原快捷键，请重新设置。",true);
        }
        capture.Click+=(_,_)=>{
            if(listening){FinishCapture();return;}
            if(session!=null){Status("请先结束本次听写。",true);return;}
            resume=active;
            if(active)Unbind();
            listening=true;
            capture.Content="请按下快捷键，Esc 取消";
            capture.Focus(FocusState.Programmatic);
        };
        capture.LostFocus+=(_,_)=>FinishCapture();
        capture.Unloaded+=(_,_)=>FinishCapture();
        capture.PreviewKeyDown+=(_,e)=>{
            if(!listening)return;
            int code=(int)e.Key;
            uint flags=Modifiers();
            if(code==192 && flags==0){e.Handled=true;return;}
            e.Handled=true;
            if(code==27 && flags==0){FinishCapture();return;}
            if(code is 16 or 17 or 18 or 91 or 92 or >=160 and <=165)return;
            var label=code==49 && flags==0 && GetAsyncKeyState(192)<0 ? "~+1" : KeyLabel(code,flags);
            if(label==null){Status("单键请使用 F1 到 F20，或选择组合键。",true);return;}
            binding.Text=label;
            notice.IsOpen=false;
            FinishCapture();
        };
        var mode=Add(Pick(new[]{"按住说话","按键切换"},config.Hold?"按住说话":"按键切换",_=>{}));
        if(!record)mode.Visibility=Visibility.Collapsed;
        else Add(Btn("恢复默认",()=>{FinishCapture();binding.Text="~+1";mode.SelectedIndex=0;}));
        Actions(Btn("保存快捷键",()=>{
            try{
                string value=binding.Text.Trim();
                FinishCapture();
                if(record||value!=""){
                    var candidate=ParseKey(value);
                    var other=record?config.Paste:config.Shortcut;
                    if(other!=""&&candidate==ParseKey(other)){Status("录音和粘贴不能使用相同的快捷键。",true);return;}
                }
                var old=config.Shortcut;var oldPaste=config.Paste;
                var wasActive=active;
                if(active)Unbind();
                if(record)config.Shortcut=value;else config.Paste=value;
                if(!Bind()){config.Shortcut=old;config.Paste=oldPaste;if(wasActive)Bind();Status("快捷键已占用。",true);return;}
                config.ShortcutsPaused=false;
                if(record)config.Hold=mode.SelectedIndex==0;
                config.Save();Go(config.Setup?"录音与快捷键":"输入设备");
            }catch(FormatException){Status("请使用功能键或有效的组合键。",true);}
        },true));
    }
    private void AfterConnect(){
        bool failed=config.Setup && !config.ShortcutsPaused && !active && !Bind();
        Go(config.Setup?"首页":"系统访问");
        if(failed)Status("快捷键未启用，请检查是否被其他应用占用。",true);
    }
    private bool Bind(){
        var binding=ParseKey(config.Shortcut);
        var paste=config.Paste==""?(0u,0):ParseKey(config.Paste);
        key=binding.key;requiredFlags=binding.flags;
        if(binding.flags==GravePrefix ? bindGrave(10)==0 : !RegisterHotKey(hwnd,10,binding.flags|0x4000,key))return false;
        if(paste.Item2!=0 && (paste.Item1==GravePrefix ? bindGrave(11)==0 : !RegisterHotKey(hwnd,11,paste.Item1|0x4000,paste.Item2))){Unbind();return false;}
        return active=true;
    }
    private void Unbind(){bindGrave(0);UnregisterHotKey(hwnd,10);UnregisterHotKey(hwnd,11);active=pressed=false;}
    private void Toggle(){
        if(session!=null||!connected)return;
        if(active)Unbind();else if(!Bind()){Status("快捷键已占用，请重新选择。",true);return;}
        config.ShortcutsPaused=!active;config.Save();
        Go("首页");
    }
    private void Cleanup(){quitting=true;updateTimer.Stop();transfer?.Cancel();Unbind();EndTest();Cancel();destroyTray();overlay.Close();}
    private void Command(int cmd){
        if(cmd==1){AppWindow.Show();Activate();return;}
        if(cmd==4){Cleanup();Close();return;}
        if(!connected)return;
        if(cmd==2){Toggle();return;}
        if(cmd is 3 or 11){
            if(session==null&&last!=""&&GetForegroundWindow()!=hwnd&&focusTarget(1,new StringBuilder(8100),8100)==1)Paste(last);
            return;
        }
        if(cmd==12){if(pressed&&config.Hold)Stop();pressed=false;return;}
        if(cmd!=10||pressed||!active)return;
        pressed=true;
        if(session==null)Start();else if(!config.Hold)Stop();
    }
    private void TestMic(){
        if(test!=null){EndTest();return;}
        if(session!=null)return;
        try{test=new Audio(Audio.Devices().GetValueOrDefault(config.Mic,uint.MaxValue));testStarted=DateTime.UtcNow;}
        catch(Exception e){Status(e.Message,true);}
    }
    private void EndTest(){test?.Dispose();test=null;if(meter!=null)meter.Value=0;}
    private static string EditSelection(string text) => text.Contains('\uFFFC') ? "" : text;
    private static int PasteLength(string text) => System.Globalization.StringInfo.ParseCombiningCharacters(text).Length;
    private void Start(){
        EndTest();
        var text=new StringBuilder(8100);
        target=CaptureTarget(text,true);
        if(target<0||System.Globalization.StringInfo.ParseCombiningCharacters(text.ToString()).Length>2000){
            Status(target<0?"无法安全识别输入目标，未开始录音。":"选区超过 2,000 字。",true);return;
        }
        try{audio=new Audio(Audio.Devices().GetValueOrDefault(config.Mic,uint.MaxValue));}
        catch(Exception e){Status(e.Message,true);return;}
        started=DateTime.UtcNow;ended=DateTime.MaxValue;
        expanded=manual=allowLocal=canRetry=copy=confirmed=false;
        var current=session=new Session(api,EditSelection(text.ToString()),api.StyleId(config.Style),config.Format);
        shown="";stage.Text=current.Editing?"正在修改选区":"正在听写";
        Display("请说话…",false);
        current.Update+=(kind,value,source)=>{if(current==session)Event(current,kind,value);};
        if(config.StartSound)MessageBeep(0);
        Panel();current.Begin();
    }
    private void Tick(){
        if(pressed&&requiredFlags!=GravePrefix&&(GetAsyncKeyState(key)>=0 || (Modifiers()&requiredFlags)!=requiredFlags)){pressed=false;if(config.Hold)Stop();}
        if(test!=null){
            try{test.Read(b=>{if(meter!=null)meter.Value=Peak(b);});}catch{EndTest();}
            if((DateTime.UtcNow-testStarted).TotalSeconds>=12)EndTest();
        }
        var s=session;if(s==null)return;
        if(GetAsyncKeyState(27)<0 && Modifiers()==0){Cancel();return;}
        s.Watch();
        if(!s.Stopped){
            var time=DateTime.UtcNow-started;
            if(time.TotalSeconds>=300){Stop();return;}
            if(!manual)stage.Text=(s.Editing?"语音修改   ":"正在听写   ")+time.ToString(@"mm\:ss");
            try{audio?.Read(b=>{level.Value=Peak(b);s.Append(b);});}catch{Stop();}
        }else if(!allowLocal&&!s.Editing&&!copy&&s.Result==""&&s.Local!=""&&(DateTime.UtcNow-ended).TotalSeconds>=3){allowLocal=true;Panel();}
    }
    private static int Peak(byte[] b){
        int peak=0;
        for(int i=0;i+1<b.Length;i+=2)peak=Math.Max(peak,Math.Abs((int)BitConverter.ToInt16(b,i)));
        return peak;
    }
    private void Stop(){
        if(session is not {} s||s.Stopped)return;
        audio?.Read(s.Append,true);audio?.Dispose();audio=null;ended=DateTime.UtcNow;
        if(!s.Editing)target=CaptureTarget(new StringBuilder(8100),false);
        if(config.EndSound)MessageBeep(0);
        s.Stop();stage.Text="正在识别";level.Value=0;Panel();
    }
    private void Event(Session s,string kind,string value){
        switch(kind){
            case "local":if(s.Raw==""&&value!="")Display(value,false);break;
            case "offline":s.Source=s.Accepted=s.Raw="";manual=true;stage.Text=value;break;
            case "asr":case "segment":Display(s.Transcript,true);break;
            case "editing":stage.Text="正在整理";break;
            case "preview":Display(value,true);break;
            case "recovering":case "notice":stage.Text=value;break;
            case "retry":case "error":case "empty":
                Stop();stage.Text=value;canRetry=kind=="retry";allowLocal=!s.Editing&&s.Local!="";Panel();break;
            case "result":Insert(s,value,false);break;
        }
    }
    private int clipboardGeneration;
    private async void PasteRestore(){
        int generation=clipboardGeneration;
        await Task.Delay(450);
        for(int i=0;i<4;i++){
            if(generation!=clipboardGeneration || clipboardText(2,"")!=0)return;
            await Task.Delay(50);
        }
        if(generation==clipboardGeneration)clipboardText(3,"");
    }
    private bool Paste(string text,bool verify=false){
        bool ok=clipboardText(0,text)!=0;
        if(ok)clipboardGeneration++;
        if(ok && !verify)PasteRestore();
        return ok;
    }
    private async void Insert(Session s,string text,bool local){
        if(session!=s||s.Result!=""||string.IsNullOrWhiteSpace(text))return;
        if(local){s.Finish("cancel");confirmed=true;}
        s.Result=text;canRetry=allowLocal=false;Display(text,true);
        if(!s.Editing)last=text;
        var value=new StringBuilder(s.Selected,8100);
        if(practiceTarget is {} box){
            if(GetForegroundWindow()!=hwnd || box!=practice || box.Text!=practiceBefore || box.SelectionStart!=practiceStart ||
                box.SelectedText!=s.Selected || !ReferenceEquals(Microsoft.UI.Xaml.Input.FocusManager.GetFocusedElement(nav.XamlRoot),box)){Fallback(s);return;}
            box.SelectedText=text;
            box.Select(practiceStart+text.Length,0);
            if(!box.Text.Equals(practiceBefore.Remove(practiceStart,s.Selected.Length).Insert(practiceStart,text))){Fallback(s,true);return;}
        }
        else if(target!=(s.Editing?2:1)||GetForegroundWindow()==hwnd||focusTarget(2,value,8100)!=target||!Paste(text,true)){Fallback(s);return;}
        else {
            stage.Text=s.Editing?"正在确认替换":"正在确认插入";
            int distance=PasteLength(text);
            bool received=false;
            foreach(int delay in new[]{60,90,150,200}){
                await Task.Delay(delay);
                if(s!=session){PasteRestore();return;}
                int state=focusTarget(3,value,8100,distance);
                if(state==1){received=true;break;}
                if(state!=2)break;
            }
            if(!received){
                if(clipboardText(3,"")==0){Fallback(s,true);return;}
                if(!confirmed)s.Finish("copy");
                confirmed=true;
                Panel(notice:true);
                await Task.Delay(1600);
                if(s==session)Cancel();
                return;
            }
            PasteRestore();
        }
        if(!confirmed)s.Finish("applied");
        confirmed=true;stage.Text="已插入";Panel();await Task.Delay(650);if(s==session)Cancel();
    }
    private void Fallback(Session s,bool uncertain=false){
        if(!confirmed)s.Finish("copy");
        confirmed=copy=true;
        stage.Text=uncertain?"未能确认插入，请先核对输入框":"未能自动插入";
        Panel();
    }
    private void Cancel(){
        if(session==null)return;
        audio?.Dispose();audio=null;
        if(!confirmed)session.Finish("cancel");
        session=null;practiceBefore="";practiceTarget=null;flash++;position=overlay.AppWindow.Position;overlay.AppWindow.Hide();transcript.Inlines.Clear();selected.Text=shown="";
    }
    private async void Display(string value,bool animate){
        string old=shown;shown=value;int id=++flash;
        transcript.Inlines.Clear();
        var a=System.Globalization.StringInfo.ParseCombiningCharacters(old).Append(old.Length).ToArray();
        var b=System.Globalization.StringInfo.ParseCombiningCharacters(value).Append(value.Length).ToArray();
        int i=0,j=0;
        while(i+1<a.Length&&i+1<b.Length&&old[a[i]..a[i+1]]==value[b[i]..b[i+1]])i++;
        while(i+j+1<a.Length&&i+j+1<b.Length&&old[a[^(j+2)]..a[^(j+1)]]==value[b[^(j+2)]..b[^(j+1)]])j++;
        if(!animate||old.Length==0||old==value||old.Length+value.Length>120){transcript.Text=value;return;}
        transcript.Inlines.Add(new Run{Text=value[..b[i]]});
        transcript.Inlines.Add(new Run{Text=old[a[i]..a[^(j+1)]],Foreground=new SolidColorBrush(Microsoft.UI.Colors.IndianRed),TextDecorations=Windows.UI.Text.TextDecorations.Strikethrough});
        transcript.Inlines.Add(new Run{Text=value[b[i]..b[^(j+1)]],Foreground=new SolidColorBrush(Microsoft.UI.Colors.SeaGreen)});
        transcript.Inlines.Add(new Run{Text=value[b[^(j+1)]..]});
        var sb=new Storyboard();
        var fade=new DoubleAnimation{From=.55,To=1,Duration=TimeSpan.FromMilliseconds(175),EasingFunction=new CubicEase{EasingMode=EasingMode.EaseOut}};
        Storyboard.SetTarget(fade,transcript);Storyboard.SetTargetProperty(fade,"Opacity");sb.Children.Add(fade);sb.Begin();
        await Task.Delay(440);
        if(id==flash)transcript.Text=value;
    }
    private StackPanel CopyPanel(Session s){
        var root=new StackPanel{Padding=new Thickness(18,14,18,18),Spacing=12};
        var header=new Grid{ColumnSpacing=8};
        header.ColumnDefinitions.Add(new ColumnDefinition());
        header.ColumnDefinitions.Add(new ColumnDefinition{Width=GridLength.Auto});
        header.ColumnDefinitions.Add(new ColumnDefinition{Width=GridLength.Auto});
        var title=Label(stage.Text,15);
        title.FontWeight=Microsoft.UI.Text.FontWeights.SemiBold;
        title.VerticalAlignment=VerticalAlignment.Center;
        var drag=new Grid{ColumnSpacing=10,Background=new SolidColorBrush(Microsoft.UI.Colors.Transparent)};
        drag.ColumnDefinitions.Add(new ColumnDefinition{Width=GridLength.Auto});
        drag.ColumnDefinitions.Add(new ColumnDefinition());
        drag.Children.Add(new FontIcon{Glyph="\uE700",FontSize=14,Opacity=.7});
        Grid.SetColumn(title,1);
        drag.Children.Add(title);
        drag.PointerPressed+=Drag;
        header.Children.Add(drag);
        Button HeaderAction(string name,string glyph,int column,Action action){
            var headerButton=Btn(name,action);
            headerButton.Style=(Style)Application.Current.Resources["SubtleButtonStyle"];
            headerButton.Content=new FontIcon{Glyph=glyph,FontSize=14};
            headerButton.MinWidth=headerButton.Width=headerButton.Height=32;
            headerButton.Padding=new Thickness(0);
            ToolTipService.SetToolTip(headerButton,name);
            Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(headerButton,name);
            Grid.SetColumn(headerButton,column);
            header.Children.Add(headerButton);
            return headerButton;
        }
        var body=Label(s.Result,17);
        body.LineHeight=25;
        body.Measure(new Windows.Foundation.Size(584,double.PositiveInfinity));
        var textHeight=Math.Max(26,Math.Ceiling(body.DesiredSize.Height));
        var toggle=HeaderAction(expanded?"收起":"展开",expanded?"\uE73F":"\uE740",1,()=>{expanded=!expanded;Panel();});
        if(textHeight<=125)toggle.Visibility=Visibility.Collapsed;
        HeaderAction("关闭","\uE711",2,Cancel);
        root.Children.Add(header);
        root.Children.Add(new ScrollViewer{
            Height=Math.Min(textHeight,expanded?250:125),Content=body,
            VerticalScrollBarVisibility=ScrollBarVisibility.Auto,HorizontalScrollMode=ScrollMode.Disabled,
            HorizontalContentAlignment=HorizontalAlignment.Stretch
        });
        var mark=new FontIcon{Glyph="\uE8C8",FontSize=17};
        var caption=Label("复制全文",16);
        caption.FontWeight=Microsoft.UI.Text.FontWeights.SemiBold;
        var label=new StackPanel{Orientation=Orientation.Horizontal,Spacing=8};
        label.Children.Add(mark);label.Children.Add(caption);
        bool copied=false;
        var button=Btn("复制全文",async()=>{
            if(s!=session || !copy || copied)return;
            if(clipboardText(1,s.Result)==0){
                title.Text=stage.Text="复制失败，请重试";
                return;
            }
            copied=true;
            toggle.IsEnabled=false;
            title.Text="已复制到剪贴板";
            caption.Text="已复制";mark.Glyph="\uE73E";
            await Task.Delay(650);
            if(session==s)Cancel();
        },true);
        button.Content=label;
        button.HorizontalContentAlignment=HorizontalAlignment.Center;
        button.MinHeight=44;
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(button,"复制全文");
        root.Children.Add(button);
        return root;
    }
    private void Panel(bool notice=false){
        if(session is not {} s)return;
        var handle=WindowNative.GetWindowHandle(overlay);
        if(overlay.Content is StackPanel previous){
            foreach(var child in previous.Children.OfType<StackPanel>())child.Children.Clear();
            foreach(var child in previous.Children.OfType<ScrollViewer>())child.Content=null;
            previous.Children.Clear();
        }
        if(overlay.AppWindow.Presenter is OverlappedPresenter p){
            p.SetBorderAndTitleBar(false,false);p.IsAlwaysOnTop=true;p.IsResizable=false;
        }
        overlay.AppWindow.IsShownInSwitchers=false;
        SetWindowLongW(handle,-20,GetWindowLongW(handle,-20)|0x08000080);
        if(notice){
            var label=Label("可能没有插入，已复制到剪贴板",16);
            label.HorizontalAlignment=HorizontalAlignment.Center;
            label.VerticalAlignment=VerticalAlignment.Center;
            overlay.Content=label;
            PlacePanel(handle,56);
            return;
        }
        if(copy){
            var result=CopyPanel(s);
            overlay.Content=result;
            result.Measure(new Windows.Foundation.Size(640,double.PositiveInfinity));
            PlacePanel(handle,(int)Math.Ceiling(result.DesiredSize.Height));
            return;
        }
        var root=new StackPanel{Padding=new Thickness(16),Spacing=12};
        var top=new StackPanel{Orientation=Orientation.Horizontal,Spacing=10};
        stage.Width=335;stage.VerticalAlignment=VerticalAlignment.Center;
        stage.PointerPressed-=Drag;stage.PointerPressed+=Drag;
        top.Children.Add(stage);
        if(!s.Stopped)top.Children.Add(Btn("结束",Stop,true));
        if(canRetry)top.Children.Add(Btn("重试",()=>{canRetry=false;s.Retry();Panel();},true));
        top.Children.Add(Btn(s.Stopped?"关闭":"取消",Cancel));
        root.Children.Add(top);
        if(s.Editing){selected.Text="选区    "+s.Selected;selected.MaxLines=1;selected.TextTrimming=TextTrimming.CharacterEllipsis;root.Children.Add(selected);}
        root.Children.Add(new ScrollViewer{Height=expanded?190:55,Content=transcript});
        var bottom=new StackPanel{Orientation=Orientation.Horizontal,Spacing=10};
        void Update(){config.Save();s.Style(api.StyleId(config.Style),config.Format);}
        if(allowLocal)bottom.Children.Add(Btn("使用本地结果",()=>Insert(s,s.Local,true),true));
        else if(s.Result==""){
            bottom.Children.Add(Pick(api.Styles,config.Style,x=>{config.Style=x;Update();}));
            bottom.Children.Add(Pick(new[]{"纯文本","Markdown"},config.Format,x=>{config.Format=x;Update();}));
            bottom.Children.Add(level);
        }
        bottom.Children.Add(Btn(expanded?"收起":"展开",()=>{expanded=!expanded;Panel();}));
        root.Children.Add(bottom);overlay.Content=root;
        PlacePanel(handle,185+(expanded?135:0)+(s.Editing?35:0));
    }
    private void PlacePanel(nint handle,int panelHeight){
        double scale=GetDpiForWindow(handle)/96.0;
        int width=(int)(640*scale),height=(int)Math.Ceiling(panelHeight*scale);
        var area=DisplayArea.GetFromWindowId(AppWindow.Id,DisplayAreaFallback.Primary).WorkArea;
        if(!overlay.AppWindow.IsVisible)overlay.AppWindow.Move(position??new PointInt32(area.X+(area.Width-width)/2,area.Y+area.Height-height-76));
        else overlay.AppWindow.Move(new PointInt32(overlay.AppWindow.Position.X,overlay.AppWindow.Position.Y+overlay.AppWindow.Size.Height-height));
        overlay.AppWindow.Resize(new SizeInt32(width,height));overlay.AppWindow.Show(false);
    }
    private void Drag(object sender,Microsoft.UI.Xaml.Input.PointerRoutedEventArgs e){
        ReleaseCapture();SendMessageW(WindowNative.GetWindowHandle(overlay),0xA1,2,0);
    }
}
