using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Windowing;
using System.Runtime.InteropServices;
using System.Diagnostics;
using System.Text.Json;
using System.Text.Json.Nodes;
using Windows.Graphics;
using WinRT.Interop;

namespace SayIt;

public partial class App : Application
{
    [DllImport("shell32.dll", CharSet=CharSet.Unicode, ExactSpelling=true)]
    private static extern int SetCurrentProcessExplicitAppUserModelID(string id);
    private Desktop? desktop;
    public App() => InitializeComponent();
    protected override void OnLaunched(LaunchActivatedEventArgs args)
    {
        if (Environment.GetCommandLineArgs().Contains("--verify-ui"))
        {
            try
            {
                desktop = new Desktop(verify: true);
                desktop.CheckControls();
                Environment.Exit(0);
            }
            catch (Exception error)
            {
                Console.Error.WriteLine(error);
                Environment.Exit(1);
            }
            return;
        }
        SetCurrentProcessExplicitAppUserModelID("Uniseem.SayIt");
        desktop = new Desktop();
        desktop.Activate();
    }
}

internal sealed class Device
{
    public string Address {get;set;} = "http://127.0.0.1:27863";
    public string Style {get;set;} = "正式";
    public string Format {get;set;} = "纯文本";
    public string Mic {get;set;} = "系统默认";
    public string Shortcut {get;set;} = "~+1";
    public bool ShortcutsPaused {get;set;}
    public string Paste {get;set;} = "";
    public bool Hold {get;set;} = true;
    public bool StartSound {get;set;}
    public bool EndSound {get;set;}
    public bool RememberLocal {get;set;}
    public bool Setup {get;set;}
    private static readonly string FilePath=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"Say It","device.json");
    public static Device Load(){
        try{return JsonSerializer.Deserialize<Device>(File.ReadAllText(FilePath))??new();}catch{return new();}
    }
    public void Save(){
        Directory.CreateDirectory(Path.GetDirectoryName(FilePath)!);
        File.WriteAllText(FilePath+".new",JsonSerializer.Serialize(this));
        File.Move(FilePath+".new",FilePath,true);
    }
}

internal sealed partial class Desktop : Window
{
    private readonly Device config;
    private readonly Service api=new();
    private readonly NavigationView nav=new(){PaneDisplayMode=NavigationViewPaneDisplayMode.Left,OpenPaneLength=222,IsSettingsVisible=false,IsBackButtonVisible=NavigationViewBackButtonVisible.Collapsed};
    private readonly StackPanel body=new(){Spacing=16,Padding=new Thickness(32),MaxWidth=730};
    private readonly InfoBar notice=new(){IsClosable=true};
    private readonly ScrollViewer scroll=new();
    private readonly DispatcherTimer poll=new(){Interval=TimeSpan.FromMilliseconds(30)};
    private readonly DispatcherTimer sync=new(){Interval=TimeSpan.FromSeconds(7)};
    private readonly DispatcherTimer debounce=new(){Interval=TimeSpan.FromMilliseconds(900)};
    private readonly string[] pages={"首页","录音与快捷键","写作与格式","个人词典","服务与同步","练习听写","使用指南"};
    private readonly nint hwnd;
    private bool connected,busy,active,tray,quitting;
    private string page="",prefDraft="",styleName="",styleId="";
    private TextBox? practice;

    private static readonly Dictionary<string,string> Languages=new(){{"简体中文（中英混排）","zh-Hans"},{"繁體中文","zh-Hant"},{"English","en"},{"Русский","ru"},{"Українська","uk"}};

    internal Desktop(bool verify = false)
    {
        config = verify ? new Device() : Device.Load();
        Title="Say It";
        SystemBackdrop=new MicaBackdrop();
        hwnd=WindowNative.GetWindowHandle(this);
        var appIcon=Path.Combine(AppContext.BaseDirectory,"SayIt.ico");
        AppWindow.SetIcon(appIcon);
        overlay.AppWindow.SetIcon(appIcon);
        scroll.Content=body;
        nav.Content=scroll;
        Content=nav;
        nav.PaneTitle="Say It";
        string[] icons={"\uE80F","\uE720","\uE70F","\uE82D","\uE753","\uE768","\uE897"};
        for(int i=0;i<pages.Length;i++)
            nav.MenuItems.Add(new NavigationViewItem{Content=pages[i],Icon=new FontIcon{Glyph=icons[i]}});
        nav.ItemInvoked+=(_,e)=>{if(e.InvokedItem is string s) Go(s);};
        nav.BackRequested+=(_,_)=>Go(connected?"首页":"登录");
        AppWindow.Closing+=(_,e)=>{if(quitting)return;if(tray){e.Cancel=true;EndTest();AppWindow.Hide();}else Cleanup();};
        callback=cmd=>DispatcherQueue.TryEnqueue(()=>Command(cmd));
        tray=!verify && initTray(hwnd,callback)!=0;
        poll.Tick+=(_,_)=>Tick();
        sync.Tick+=async (_,_)=>{
            if(api.Local && connected) api.RetryReview();
            if(api.Local||!connected||busy||session!=null||prefDraft!=Pref||page is "同步冲突" or "编辑风格"||nav.XamlRoot?.Content is null)return;
            await Guard(async ()=>{
                var old=Rev;await api.Refresh();
                if(Rev==old)return;
                if(page=="全局偏好" && prefDraft!=Pref){Status("另一台设备更新了偏好，请检查后保存。");return;}
                prefDraft=Pref;
                if(page is "首页" or "个人词典" or "写作与格式" or "服务与同步")Go(page);
            });
        };
        debounce.Tick+=async (_,_)=>{debounce.Stop();await SavePreference();};
        if (!verify) {
            sync.Start();poll.Start();
            updateTimer.Tick+=async (_,_)=>await CheckRelease();
            updateTimer.Start();
            _=CheckRelease();
        }
        if (!verify && config.RememberLocal)
        {
            try { EnterLocal(Profile.Load().Models); }
            catch { Go("本地模式"); Status("请检查本机保存的模型和密钥。",true); }
        }
        else Go("欢迎");
    }
    private void EnterLocal(Models models)
    {
        api.UseLocal(models);
        connected=true;
        prefDraft=Pref;
        if(!api.Styles.Contains(config.Style))config.Style="正式";
        config.RememberLocal=true;
        config.Save();
        AfterConnect();
    }
    // The UI check needs a desktop session. It never registers global hooks.
    internal static void CheckRuntime()
    {
        Providers.Check();
        LocalAgent.Check();
        if (new Device().Style!="正式" || !Service.Presets.SequenceEqual(new[]{"正式","自然","简洁","文言文"}))
            throw new InvalidOperationException("Unexpected style presets");
        var legacy=JsonSerializer.Deserialize<Models>("{}")!;
        var local=legacy with {ASRKey="test",LLMKey="test"};
        local.Validate();
        if (local.StreamModel!="qwen-audio-4-asr-streaming" || local.FileModel!="qwen-audio-4-asr")
            throw new InvalidOperationException("Missing ASR defaults");
        var custom=local with {StreamURL="wss://example.org/live",FileURL="https://example.org/file",Base="https://example.org/chat/completions/"};
        custom.Validate();
        if (custom.StreamEndpoint!=custom.StreamURL || custom.FileEndpoint!=custom.FileURL || custom.ChatEndpoint!=custom.Base.TrimEnd('/'))
            throw new InvalidOperationException("Incorrect model endpoints");
        foreach (var invalid in new[]{legacy,local with {StreamModel=" "},local with {FileModel=""},local with {LLMKey=""},local with {StreamURL="https://example.org"}}) {
            try { invalid.Validate(); } catch(InvalidOperationException) { continue; }
            throw new InvalidOperationException("Invalid model configuration accepted");
        }
        if (EditSelection("\uFFFC")!="" || EditSelection("A\uFFFC")!="" || EditSelection("字")!="字")
            throw new InvalidOperationException("Invalid selection routing");
        if (PasteLength("好🦉\r\n")!=3) throw new InvalidOperationException("Invalid caret distance");
        using var icon = new BinaryReader(File.OpenRead(Path.Combine(AppContext.BaseDirectory,"SayIt.ico")));
        if (icon.ReadUInt32()!=0x10000 || icon.ReadUInt16()<10) throw new InvalidDataException("Missing icon sizes");
        if (Service.Normalize("localhost：27863/") != "https://localhost:27863") throw new InvalidOperationException("Address normalization");
        if (ParseKey(new Device().Shortcut)!=(GravePrefix,49) || ParseKey("Shift+W")!=(4u,87) || ParseKey("Ctrl+Shift+,")!=(6u,188))
            throw new InvalidOperationException("Shortcut defaults");
        if (ParseKey("Alt+Shift+Space") != (5u,32)) throw new InvalidOperationException("Shortcut");
        if (KeyLabel(65,0)!=null || KeyLabel(16,0)!=null || KeyLabel(32,0)!=null)
            throw new InvalidOperationException("Unsafe single key");
        for(int code=112;code<=131;code++)
            if (ParseKey(KeyLabel(code,0)!)!=(0u,code)) throw new InvalidOperationException("Function key");
        foreach(int code in new[]{32,48,65,90,112,87,123}.Concat(keyNames.Keys))
            for(uint flags=1;flags<=15;flags++)
                if(ParseKey(KeyLabel(code,flags)!)!=(flags,code)) throw new InvalidOperationException("Shortcut round trip");
        var system = NativeLibrary.Load(Path.Combine(AppContext.BaseDirectory, "SayItSystem.dll"));
        foreach (var symbol in new[] { "focusTarget", "clipboardText", "initTray", "destroyTray" }) NativeLibrary.GetExport(system, symbol);
        foreach (var language in new[] { "zh-Hans", "en" })
        {
            using var decoder = new Preview(language);
            for (int i=0; i<10; i++) decoder.Feed(new byte[3200]);
            decoder.Feed(null);
        }
    }
    internal void CheckControls()
    {
        Go("登录");
        connected = config.Setup = true;
        foreach (string name in pages.Concat(new[] { "录音快捷键", "粘贴上次听写", "全局偏好", "自定义风格", "数据与权限" }))
        {
            Go(name);
            if (body.Children.Count < 3) throw new InvalidOperationException("Missing view controls");
        }
    }

    private string Pref=>api.Settings["Preferences"]?.ToString()??"";
    private long Rev=>api.Settings["Rev"]?.GetValue<long>()??0;
    private JsonObject Copy()=>api.Settings.DeepClone().AsObject();
    private void Status(string text,bool error=false){
        notice.Severity=error?InfoBarSeverity.Warning:InfoBarSeverity.Informational;
        notice.Message=text;notice.IsOpen=true;
    }
    private async Task Guard(Func<Task> action){
        if(busy){Status("正在同步，请稍后再试。");return;}
        busy=true;
        try{await action();}
        catch(HttpRequestException e)when(e.StatusCode==System.Net.HttpStatusCode.Conflict){
            await RefreshConflict();
        }
        catch(Exception e){Status(e.Message,true);}
        finally{busy=false;}
    }
    private async Task RefreshConflict(){
        try{
            string local=prefDraft;
            await api.Refresh();
            prefDraft=local;
            Go("同步冲突");
        }catch{Status("服务不可用，修改暂未保存。",true);}
    }
    private async Task SavePreference(){
        if(!connected||prefDraft==Pref)return;
        if(busy){debounce.Start();return;}
        await Guard(async()=>{var v=Copy();v["Preferences"]=prefDraft;await api.Save(v);Status(api.Local?"已保存到本机":"已同步    版本 "+Rev);});
    }
    private void Open(string uri)=>Process.Start(new ProcessStartInfo(uri){UseShellExecute=true});
    private async Task<bool> Confirm(string title,string detail,string yes){
        var d=new ContentDialog{XamlRoot=nav.XamlRoot,Title=title,Content=new TextBlock{Text=detail,TextWrapping=TextWrapping.Wrap},PrimaryButtonText=yes,CloseButtonText="取消",DefaultButton=ContentDialogButton.Close};
        return await d.ShowAsync()==ContentDialogResult.Primary;
    }
    private T Add<T>(T c)where T:UIElement{body.Children.Add(c);return c;}
    private static TextBlock Label(string s,double size=14)=>new(){Text=s,FontSize=size,TextWrapping=TextWrapping.Wrap};
    private static Button Btn(string text,Action action,bool primary=false){
        var b=new Button{Content=text,MinWidth=102,HorizontalAlignment=HorizontalAlignment.Stretch};
        if(primary)b.Style=(Style)Application.Current.Resources["AccentButtonStyle"];
        b.Click+=(_,_)=>action();return b;
    }
    private void Actions(params Button[] buttons){
        var row=Add(new StackPanel{Orientation=Orientation.Horizontal,Spacing=10,HorizontalAlignment=HorizontalAlignment.Right});
        foreach(var b in buttons)row.Children.Add(b);
    }
    private void Row(string name,string value,Action action){
        var g=new Grid{ColumnSpacing=10};
        g.ColumnDefinitions.Add(new ColumnDefinition());g.ColumnDefinitions.Add(new ColumnDefinition{Width=GridLength.Auto});
        var v=Label(value+"    ›");v.Opacity=.68;Grid.SetColumn(v,1);g.Children.Add(Label(name));g.Children.Add(v);
        var b=Btn(name,action);b.HorizontalContentAlignment=HorizontalAlignment.Stretch;b.Content=g;b.Padding=new Thickness(16);Add(b);
    }
    private static ComboBox Pick(IEnumerable<string> items,string current,Action<string> changed){
        var box=new ComboBox{ItemsSource=items.ToArray(),SelectedItem=current,MinWidth=122,HorizontalAlignment=HorizontalAlignment.Stretch};
        box.SelectionChanged+=(_,_)=>{if(box.SelectedItem is string s)changed(s);};return box;
    }
    private void Switch(string label,bool on,Action<bool> change){
        var t=Add(new ToggleSwitch{Header=label,IsOn=on,OnContent="开启",OffContent="关闭"});
        t.Toggled+=(_,_)=>{change(t.IsOn);config.Save();};
    }
    private void Go(string target)
    {
        if(!connected && target is not ("登录" or "本地模式" or "欢迎" or "数据与权限"))return;
        if(page=="同步冲突" && target!="同步冲突"){Status("请先选择要保留的版本。");return;}
        if(target!="输入设备")EndTest();
        var setup=!connected||!config.Setup;
        if(page==""||nav.IsPaneVisible==setup) AppWindow.Resize(new SizeInt32(setup?650:946,setup?624:748));
        nav.IsPaneVisible=!setup;
        nav.IsPaneToggleButtonVisible=!setup;
        nav.IsBackButtonVisible=(!setup&&!pages.Contains(target))?NavigationViewBackButtonVisible.Visible:NavigationViewBackButtonVisible.Collapsed;
        var ix=Array.IndexOf(pages,target);if(ix>=0)nav.SelectedItem=nav.MenuItems[ix];
        page=target;notice.IsOpen=false;practice=null;
        body.Children.Clear();scroll.ChangeView(0,0,null,true);
        var header=Add(new Grid{ColumnSpacing=10});
        header.ColumnDefinitions.Add(new ColumnDefinition());
        header.ColumnDefinitions.Add(new ColumnDefinition{Width=GridLength.Auto});
        header.Children.Add(Label(target=="欢迎"?"Say It":target,27));
        updateButton=Btn(updateLabel,UpdateClick,true);
        SetUpdateLabel(updateLabel);
        Grid.SetColumn(updateButton,1);
        header.Children.Add(updateButton);
        Add(notice);
        switch(target){
            case "欢迎":
                Add(new Microsoft.UI.Xaml.Controls.Image{
                    Source=new Microsoft.UI.Xaml.Media.Imaging.BitmapImage(new Uri(Path.Combine(AppContext.BaseDirectory,"SayIt.png"))),
                    Width=76,Height=76,Margin=new Thickness(0,28,0,6)});
                Add(Label("说出来，写下来。",24));Add(Label("在输入框内说话，松开快捷键即可输入。选中文字后说出修改要求。"));
                Row("本地模式","填写两个密钥，本机学习词典",()=>Go("本地模式"));
                Row("在线服务","连接自托管服务，跨设备同步",()=>Go("登录"));
                Add(Btn("数据与权限",()=>Go("数据与权限")));break;
            case "登录":
                var address=Add(new TextBox{Header="服务地址",Text=config.Address,PlaceholderText="https://example.com"});
                Add(Label("支持域名、IP 地址和自定义端口。请使用部署时设置的服务密码。"));
                var password=Add(new PasswordBox{Header="登录密码"});
                Add(Label("连接后同步模型密钥和词典。云端已有的密钥会覆盖本机对应配置，空缺的密钥由本机补齐。"));
                Actions(Btn("本地模式",()=>Go("本地模式")),Btn("打开管理后台",()=>{try{Open(Service.Normalize(address.Text));}catch{Status("请检查服务地址",true);}}),
                    Btn("连接",async()=>await Guard(async()=>{
                        string url=Service.Normalize(address.Text);
                        if(url.StartsWith("http://")&&!await Confirm("继续使用 HTTP？","密码、模型密钥和文字会明文传输。","继续连接"))return;
                        string pwd=password.Password;password.Password="";
                        await api.Login(url,pwd);
                        connected=true;prefDraft=Pref;config.Address=url;config.RememberLocal=false;config.Save();
                        if(!api.Styles.Contains(config.Style))config.Style="正式";
                        AfterConnect();
                    }),true));break;
            case "本地模式":
                Add(Label("无需部署 Say It 服务。音频直发百炼，转录文本发给 DeepSeek。密钥由 Windows 加密保存。内置 Codex 每 10 次修改复核一次。"));
                Models saved;
                try{saved=Profile.Load().Models;}catch{Status("无法读取本机配置。",true);break;}
                var asr=Add(new PasswordBox{Header="阿里云百炼 API Key（必填）",Password=saved.ASRKey});
                var llm=Add(new PasswordBox{Header="DeepSeek API Key",Password=saved.LLMKey});
                var advanced=new StackPanel{Spacing=12};
                var region=saved.Region;
                advanced.Children.Add(Label("百炼地域"));
                advanced.Children.Add(Pick(new[]{"cn-beijing","ap-southeast-1"},region,x=>region=x));
                TextBox Option(string label,string value,string hint="") {
                    var box=new TextBox{Header=label,Text=value,PlaceholderText=hint};
                    advanced.Children.Add(box);
                    return box;
                }
                var workspace=Option("工作空间 ID（可选）",saved.Workspace);
                var streamModel=Option("实时识别模型（必填）",saved.StreamModel);
                var streamURL=Option("实时端点",saved.StreamURL,"wss，留空使用地域默认值");
                var fileModel=Option("文件识别模型（必填）",saved.FileModel);
                var fileURL=Option("文件端点",saved.FileURL,"https，留空使用地域默认值");
                var modelName=Option("DeepSeek 模型名称",saved.Model);
                var endpoint=Option("DeepSeek 接口地址",saved.Base);
                Add(new Expander{Header="高级设置",Content=advanced,HorizontalAlignment=HorizontalAlignment.Stretch,HorizontalContentAlignment=HorizontalAlignment.Stretch});
                bool changedASR=false,changedLLM=false;
                asr.PasswordChanged+=(_,_)=>changedASR=true;
                llm.PasswordChanged+=(_,_)=>changedLLM=true;
                Actions(Btn("返回",()=>Go(connected?"服务与同步":"登录")),Btn("保存并使用",async()=>await Guard(()=>{
                    var next=new Models(asr.Password.Trim(),region,workspace.Text.Trim(),endpoint.Text.Trim(),modelName.Text.Trim(),llm.Password.Trim(),
                        streamModel.Text.Trim(),fileModel.Text.Trim(),streamURL.Text.Trim(),fileURL.Text.Trim());
                    if(!changedASR && saved.ASRKey!="" && (next.StreamEndpoint!=saved.StreamEndpoint || next.FileEndpoint!=saved.FileEndpoint)){
                        asr.Password="";
                        throw new InvalidOperationException("识别端点已更改，请重新输入百炼密钥。");
                    }
                    if(!changedLLM && saved.LLMKey!="" && next.ChatEndpoint!=saved.ChatEndpoint){
                        llm.Password="";
                        throw new InvalidOperationException("接口地址已更改，请重新输入 DeepSeek 密钥。");
                    }
                    EnterLocal(next);
                    return Task.CompletedTask;
                }),true));break;
            case "系统访问":
                Add(Label("仅主动触发时采集声音。请允许桌面应用访问麦克风。密码框和无法确认安全性的输入框不会录音。"));
                Add(Btn("打开麦克风隐私设置",()=>Open("ms-settings:privacy-microphone")));
                Add(Btn("选择快捷键",()=>Go("录音快捷键"),true));break;
            case "首页":
                var hero=Add(new StackPanel{Spacing=14,HorizontalAlignment=HorizontalAlignment.Center,Margin=new Thickness(0,16,0,20)});
                hero.Children.Add(Label(!active?"快捷键已暂停":config.Hold?"按住快捷键，开始说话":"按一下快捷键，开始说话",22));
                hero.Children.Add(new FontIcon{Glyph="\uE720",FontSize=44,Foreground=(Brush)Application.Current.Resources["AccentTextFillColorPrimaryBrush"]});
                hero.Children.Add(Btn(config.Shortcut,()=>Go("录音快捷键")));
                Row("输入设备",config.Mic,()=>Go("输入设备"));Row("写作风格",config.Style,()=>Go("写作与格式"));Row("输出格式",config.Format,()=>Go("写作与格式"));
                Actions(Btn("练习听写",()=>Go("练习听写")),Btn(active?"暂停快捷键":"启用快捷键",Toggle,true));break;
            case "录音与快捷键":
                Row("录音快捷键",config.Shortcut,()=>Go("录音快捷键"));Row("输入设备",config.Mic,()=>Go("输入设备"));
                Row("粘贴上次听写",config.Paste,()=>Go("粘贴上次听写"));
                Switch("开始录音时播放提示音",config.StartSound,x=>config.StartSound=x);
                Switch("结束录音时播放提示音",config.EndSound,x=>config.EndSound=x);
                Add(Btn("麦克风权限",()=>Open("ms-settings:privacy-microphone")));break;
            case "录音快捷键":case "粘贴上次听写":Shortcut(target=="录音快捷键");break;
            case "输入设备":
                Add(Pick(Audio.Devices().Keys,config.Mic,x=>{EndTest();config.Mic=x;config.Save();}));
                Add(Label("检测仅在本机进行，不上传或保存录音。"));
                meter=Add(new ProgressBar{Maximum=32768});
                Actions(Btn("检测或停止",TestMic),Btn("完成",()=>Go(config.Setup?"首页":"练习听写"),true));break;
            case "练习听写":
                Add(Label("点击练习框，使用 "+config.Shortcut+" 说「明天下午三点开会」。选中文字后再说出修改要求。"));
                practice=Add(new TextBox{AcceptsReturn=true,Height=185,TextWrapping=TextWrapping.Wrap,PlaceholderText="在这里练习"});
                Actions(Btn("修改快捷键",()=>Go("录音快捷键")),Btn("完成",()=>{config.Setup=true;config.Save();Go("首页");},true));break;
            case "服务与同步":
                if(api.Local){
                    Add(Label("本地模式    "+api.Device.Models.Model));
                    Row("本机模型","编辑密钥和地址",()=>Go("本地模式"));
                    Row("数据与权限","",()=>Go("数据与权限"));
                    Add(Btn("连接自托管服务",()=>{if(session!=null||busy)return;api.PauseReview();if(active)Unbind();connected=false;config.RememberLocal=false;config.Save();Go("登录");}));break;
                }
                Add(Label(config.Address));Add(Label("版本 "+Rev));
                Row("管理后台","模型和历史记录",()=>Open(config.Address));Row("数据与权限","",()=>Go("数据与权限"));
                Actions(Btn("同步设置",async()=>await Guard(async()=>{await api.Refresh();Go(page);})),Btn("断开连接",async()=>{
                    if(busy||session!=null||!await Confirm("断开服务连接？","录音快捷键将暂停。","断开连接"))return;
                    if(active)Unbind();connected=false;last="";prefDraft="";
                    try{await api.Call("logout",new{});}catch{}
                    Go("欢迎");
                }));break;
            case "数据与权限":
                Add(Label("TinyASR 在本机预览。本机将音频直发百炼，将转录与选区直发文字模型。录音仅在本次会话中暂存。"));
                Add(Label("连接自托管服务后，转录、成稿和选区默认保留 7 天，实际期限以管理后台为准。"));
                Add(Btn("返回",()=>Go(connected?"服务与同步":"登录")));break;
            case "使用指南":
                Row("版本更新","查看 GitHub 正式版",()=>Open("https://github.com/Uniseem/say-it/releases/latest"));
                Row("试用听写和选区修改","按 Esc 取消",()=>Go("练习听写"));Row("无法录音","检查设备",()=>Go("输入设备"));
                Add(Label("网络中断时可继续说话，结束后自动重传。普通听写可手动使用本地结果。焦点变化时点击复制，再手动粘贴。"));break;
            default:Writing(target);break;
        }
    }
}
