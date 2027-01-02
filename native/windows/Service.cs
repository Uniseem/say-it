using System.Net;
using System.Security.Cryptography;
using System.Net.Http.Headers;
using System.Net.WebSockets;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;
using System.Threading.Channels;
using System.Runtime.InteropServices;

namespace SayIt;

internal sealed partial class Service
{
    private readonly HttpClient http = new(new HttpClientHandler { AllowAutoRedirect = false }) { Timeout = TimeSpan.FromSeconds(110) };
    public string Address { get; private set; } = "";
    public string Token { get; private set; } = "";
    public JsonObject Settings { get; private set; } = new();
    public static string Normalize(string input)
    {
        var address = input.Trim().Replace('：', ':').TrimEnd('/');
        if (!address.Contains("://")) address = "https://" + address;
        if (!Uri.TryCreate(address, UriKind.Absolute, out var url) || url.Scheme is not ("https" or "http") ||
            url.Host == "" || url.Port <= 0 || url.UserInfo != "" || url.Query != "" || url.Fragment != "" || address.EndsWith(':'))
            throw new InvalidOperationException("请检查服务地址和端口。");
        return url.AbsoluteUri.TrimEnd('/');
    }

    public async Task<JsonNode?> Call(string method, object? value = null)
    {
        using var request = new HttpRequestMessage(value == null ? HttpMethod.Get : HttpMethod.Post, Address + "/api/" + method);
        if (Token != "") request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", Token);
        if (value != null) request.Content = new StringContent(JsonSerializer.Serialize(value), Encoding.UTF8, "application/json");
        using var result = await http.SendAsync(request);
        var body = JsonNode.Parse(await result.Content.ReadAsStringAsync());
        if (!result.IsSuccessStatusCode)
            throw new HttpRequestException(body?["error"]?.ToString() ?? "服务请求失败", null, result.StatusCode);
        return body;
    }

    public Profile Device { get; private set; } = new();
    public bool Local => Token == "";
    public async Task Login(string url, string password)
    {
        var remote = new Service { Address = Normalize(url) };
        remote.Token = (await remote.Call("login", new { Password = password, Desktop = true }))!["token"]!.ToString();
        var profile = Profile.Load();
        var local = profile.Models;
        var cfg = (await remote.Call("device"))!["Models"]!.Deserialize<Models>()!;
        if (cfg.ASRKey != "") local = local with { ASRKey = "" };
        if (cfg.LLMKey != "") local = local with { LLMKey = "" };
        if (profile.Pending || local.ASRKey != "" || local.LLMKey != "")
            cfg = (await remote.Call("device", new { Models = local, Terms = profile.Pending ? profile.Settings["Terms"] : null }))!["Models"]!.Deserialize<Models>()!;
        var settings = (await remote.Call("settings"))!.AsObject();
        cfg.Validate();
        SaveDevice(new(cfg, settings, false, profile.Models.ChatEndpoint==cfg.ChatEndpoint ? profile.Recent : []));
        Address = remote.Address;
        Token = remote.Token;
    }
    public void UseLocal(Models models)
    {
        models.Validate();
        var profile=Profile.Load();
        PauseReview();
        SaveDevice(profile with { Models = models, Edits = profile.Models.ChatEndpoint==models.ChatEndpoint ? profile.Recent : [] });
        Token = Address = "";
        _=Review();
    }
    private void SaveDevice(Profile next)
    {
        if (!JsonNode.DeepEquals(next.Settings, Device.Settings) || next.Models != Device.Models || next.Pending != Device.Pending || !ReferenceEquals(next.Edits,Device.Edits))
            next.Save();
        Device = next;
        Settings = next.Settings;
    }
    public async Task Refresh()
    {
        if (Local) return;
        var token = Token;
        var models = (await Call("device"))!["Models"]!.Deserialize<Models>()!;
        var settings = (await Call("settings"))!.AsObject();
        models.Validate();
        if (Token == token) SaveDevice(new(models, settings, false, models.ChatEndpoint==Device.Models.ChatEndpoint ? Device.Recent : []));
    }
    public async Task Save(JsonObject next)
    {
        next["Device"] = "Windows";
        if (Local)
        {
            if (!JsonNode.DeepEquals(next["Rev"],Settings["Rev"])) throw new InvalidOperationException("词典刚刚更新，请重新保存。");
            long now=DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
            next["Updated"]=now;
            if (next["Terms"] is JsonArray terms) {
                foreach (var t in terms.OfType<JsonObject>())
                    if (t["Updated"]==null) t["Updated"]=now;
                if (terms.Count>200) next["Terms"]=LocalAgent.Compact(terms);
            }
            var pending = Device.Pending || !JsonNode.DeepEquals(Settings["Terms"],next["Terms"]);
            next["Rev"] = (next["Rev"]?.GetValue<long>() ?? 0) + 1;
            SaveDevice(new(Device.Models,next,pending,Device.Recent));
        }
        else SaveDevice(new(Device.Models,(await Call("settings", next))!.AsObject(),false,Device.Edits));
    }
    public async Task Record(object record)
    {
        if (Local) return;
        try { await Call("record", record); }
        catch (Exception) { /* Never repeat a paste on a history failure. */ }
    }
    internal static readonly string[] Presets = {"正式","自然","简洁","文言文"};
    internal static string CustomLabel(string name) => Presets.Contains(name) ? name+"（自定义）" : name;
    public string StyleId(string name)
    {
        if (Presets.Contains(name)) return name;
        var id=(Settings["Styles"] as JsonObject)?.FirstOrDefault(x=>CustomLabel(x.Value!["Name"]!.ToString())==name).Key;
        return id=="文言文" ? "custom:文言文" : id??"正式";
    }
    public string[] Styles => Presets.Concat((Settings["Styles"] as JsonObject ?? new()).Select(x=>CustomLabel(x.Value!["Name"]!.ToString()))).ToArray();
}

internal sealed class Preview : IDisposable
{
    [DllImport("tinyasr")] static extern nint tinyasr_load(byte[] data, nuint size, byte[] vad, nuint vadSize, byte[] err, nuint cap);
    [DllImport("tinyasr")] static extern nint tinyasr_session_new(nint model, [MarshalAs(UnmanagedType.LPUTF8Str)]string lang, nint clock, uint beam, int lowCpu, byte[] error, nuint cap);
    [DllImport("tinyasr")] static extern nint tinyasr_session_push(nint session, float[] samples, nuint count);
    [DllImport("tinyasr")] static extern nint tinyasr_session_finish(nint session);
    [DllImport("tinyasr")] static extern void tinyasr_session_free(nint session);
    [DllImport("tinyasr")] static extern void tinyasr_free(nint model);
    private nint model, session;
    private string committed = "", partial = "";
    public Preview(string language)
    {
        byte[] Read(string file) => File.ReadAllBytes(Path.Combine(AppContext.BaseDirectory, "models", file));
        var data = Read(language.StartsWith("zh") ? "zh.tzf" : "en-ru-uk.tzf");
        var vad = Read("silero_vad.onnx");
        var error = new byte[512];
        model = tinyasr_load(data, (nuint)data.Length, vad, (nuint)vad.Length, error, 512);
        if (model != 0) session = tinyasr_session_new(model, language, 0, 4, 0, error, 512);
        if (session == 0) { Dispose(); throw new InvalidOperationException("本地模型不可用"); }
    }
    static string Join(string text, JsonNode? words)
    {
        if (words is JsonArray a) foreach (var word in a)
        {
            if (text.Length > 0 && !text.EndsWith('\n') && word?["join"]?.GetValue<bool>() != true) text += " ";
            text += word?["text"]?.ToString();
        }
        return text;
    }
    public string Feed(byte[]? bytes)
    {
        nint raw;
        if (bytes == null) raw = tinyasr_session_finish(session);
        else
        {
            float[] samples = new float[bytes.Length/2];
            for (int i=0;i<samples.Length;i++) samples[i] = BitConverter.ToInt16(bytes,i*2)/32768f;
            raw = tinyasr_session_push(session,samples,(nuint)samples.Length);
        }
        if (raw != 0 && JsonNode.Parse(Marshal.PtrToStringUTF8(raw)!) is JsonArray events)
        foreach (var ev in events)
        {
            switch (ev!["type"]?.ToString())
            {
                case "commit": committed = Join(committed,ev["words"]); partial = ""; break;
                case "replace": committed = Join("",ev["words"]); partial = ""; break;
                case "partial": partial = Join(Join(committed,ev["open"]),ev["tail"])[committed.Length..]; break;
            }
        }
        return committed + partial;
    }
    public void Dispose()
    {
        if (session != 0) tinyasr_session_free(session);
        if (model != 0) tinyasr_free(model);
        session = model = 0;
    }
}

internal sealed class Session(Service server, string selection, string style, string format)
{
    public readonly string Id = Guid.NewGuid().ToString();
    public readonly string Selected = selection;
    public bool Editing => Selected.Length != 0;
    public bool Stopped { get; private set; }
    public string Local = "", Raw = "", Result = "", Source = "", Accepted = "";
    public string Transcript => Source.Length > 0 && Raw.StartsWith(Source, StringComparison.Ordinal) ? Accepted + Raw[Source.Length..] : Raw;
    private readonly MemoryStream pcm = new();
    private readonly Channel<byte[]> localFrames = Channel.CreateUnbounded<byte[]>();
    private readonly Channel<byte[]> frames = Channel.CreateUnbounded<byte[]>();
    private readonly CancellationTokenSource cancel = new();
    private readonly Profile profile = server.Device;
    private CancellationTokenSource? input, editor;
    private bool offline, terminal, final;
    private string committed = "";
    private DateTime limit = DateTime.MaxValue;
    public event Action<string,string,string>? Update;
    public void Begin()
    {
        _ = Decode(profile.Settings["Language"]?.ToString() ?? "zh-Hans");
        _ = Recognize(false);
    }
    private async Task Decode(string lang)
    {
        try
        {
            using var decoder = await Task.Run(() => new Preview(lang));
            await foreach(var block in localFrames.Reader.ReadAllAsync(cancel.Token))
            {
                var text = await Task.Run(() => decoder.Feed(block), cancel.Token);
                if (!terminal && Local != text) { Local = text; Update?.Invoke("local", text, ""); }
            }
            if (!terminal) { Local = await Task.Run(() => decoder.Feed(null)); Update?.Invoke("local", Local, ""); }
        }
        catch (OperationCanceledException) { }
        catch (Exception) { if (!terminal) Update?.Invoke("notice","本地预览不可用，仍可使用云端识别。",""); }
    }
    public void Append(byte[] bytes)
    {
        if (Stopped || terminal) return;
        var n = (int)Math.Min(bytes.Length,9600000-pcm.Length);
        if (n!=bytes.Length) bytes=bytes[..n];
        if (n>0)
        {
            pcm.Write(bytes);
            localFrames.Writer.TryWrite(bytes);
            if (!offline) frames.Writer.TryWrite(bytes);
        }
    }
    public void Style(string id,string mode)
    {
        style=id; format=mode;
        ResetEditor();
        Edit();
    }
    private void ResetEditor()
    {
        editor?.Cancel();
        editor=null;
        Source=Accepted="";
    }
    public void Stop()
    {
        if (Stopped || terminal) return;
        Stopped=true;
        localFrames.Writer.TryComplete();
        frames.Writer.TryComplete();
        if (offline) _=Recognize(true);
        else limit=DateTime.UtcNow.AddSeconds(20);
    }
    public void Watch()
    {
        if (!terminal && DateTime.UtcNow > limit) Lose();
    }
    private void Lose()
    {
        limit=DateTime.MaxValue;
        input?.Cancel();
        ResetEditor();
        offline=true;
        committed=Raw="";
        Update?.Invoke("offline","连接中断，录完后恢复","");
        if (Stopped) _=Recognize(true);
    }
    public void Retry()
    {
        if (terminal || !Stopped) return;
        if (final) Edit();
        else _=Recognize(true);
    }
    private async Task Recognize(bool file)
    {
        using var task = new CancellationTokenSource();
        input=task;
        try
        {
            if (file) Update?.Invoke("recovering","正在恢复完整录音","");
            void Show(string text,bool complete)
            {
                if (task.IsCancellationRequested) return;
                Raw=text;
                Update?.Invoke("asr",text,"");
                if (complete && !Editing) { committed=text; Edit(); }
            }
            var provider=new Providers(profile.Models);
            var result=file ? await provider.Recover(pcm.ToArray(),Show,task.Token) :
                await provider.Stream(frames.Reader,Show,task.Token);
            if (task.IsCancellationRequested) return;
            if (!Stopped || (!file && result=="" && Providers.Voiced(pcm.ToArray()))) throw new InvalidDataException();
            limit=DateTime.MaxValue;
            final=true;
            Raw=committed=result;
            if (string.IsNullOrWhiteSpace(result)) { Update?.Invoke("empty","没有识别到语音",""); return; }
            Update?.Invoke("editing",result,"");
            Edit();
        }
        catch (Exception) when (task.IsCancellationRequested) {}
        catch (Exception)
        {
            if (!file) Lose();
            else Update?.Invoke("retry","识别失败，请检查百炼密钥、账户余额和网络。","");
        }
        finally { if (input==task) input=null; }
    }
    private async void Edit()
    {
        if (terminal || committed=="" || editor!=null || (Editing && !final)) return;
        if (Source==committed && Accepted!="")
        {
            if (final) Update?.Invoke("result",Accepted,"");
            return;
        }
        using var task=new CancellationTokenSource();
        editor=task;
        var text=committed;
        try
        {
            var next=await new Providers(profile.Models).Rewrite(profile.Settings,Selected,style,format,text,Source,Accepted,
                t=>{ if (!task.IsCancellationRequested && final) Update?.Invoke("preview",t,""); },task.Token);
            if (task.IsCancellationRequested) return;
            Source=text; Accepted=next;
            if (!final || text!=committed) Update?.Invoke("segment",next,text);
        }
        catch (Exception)
        {
            if (task.IsCancellationRequested || text==committed && !final) return;
            if (text==committed) { Update?.Invoke("retry","整理失败，请检查文字模型后重试。",""); return; }
        }
        finally { if (editor==task) editor=null; }
        Edit();
    }
    public void Finish(string outcome)
    {
        if (terminal) return;
        terminal=true;
        input?.Cancel(); editor?.Cancel(); cancel.Cancel();
        frames.Writer.TryComplete(); localFrames.Writer.TryComplete();
        if (server.Local)
        {
            var edit=LocalEdit.Create(Editing?"edit":"dictate",outcome,Selected,Raw,Result);
            if (edit!=null) _=server.Review(edit);
        }
        else if (outcome!="cancel") _=server.Record(new { ID=Id, Mode=Editing?"edit":"dictate", Selection=Selected, Style=style,
            Format=format, Raw, Text=Result, Duration=pcm.Length/32, Outcome=outcome, Rev=profile.Settings["Rev"] });
        pcm.Dispose();
    }
}

[method: System.Text.Json.Serialization.JsonConstructor]
internal sealed record Profile(Models Models, JsonObject Settings, bool Pending, LocalEdit[]? Edits=null)
{
    [System.Text.Json.Serialization.JsonIgnore]
    public LocalEdit[] Recent => (Edits??[]).Where(r=>r.Created>DateTimeOffset.UtcNow.AddDays(-7).ToUnixTimeMilliseconds()).ToArray();
    public Profile() : this(new(), new JsonObject { ["Language"]="zh-Hans", ["Retention"]=7, ["Terms"]=new JsonArray() }, false) {}
    private static string FileName => Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"SayIt","profile.dat");
    public static Profile Load()
    {
        if (!File.Exists(FileName)) return new();
        var bytes=ProtectedData.Unprotect(File.ReadAllBytes(FileName),null,DataProtectionScope.CurrentUser);
        return JsonSerializer.Deserialize<Profile>(bytes)!;
    }
    public void Save()
    {
        Directory.CreateDirectory(Path.GetDirectoryName(FileName)!);
        File.WriteAllBytes(FileName+".tmp",ProtectedData.Protect(JsonSerializer.SerializeToUtf8Bytes(this),null,DataProtectionScope.CurrentUser));
        File.Move(FileName+".tmp", FileName,true);
    }
}
