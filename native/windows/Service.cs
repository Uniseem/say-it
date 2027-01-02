using System.Net;
using System.Net.Http.Headers;
using System.Net.WebSockets;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;
using System.Threading.Channels;
using System.Runtime.InteropServices;

namespace SayIt;

internal sealed class Service
{
    private readonly HttpClient http = new(new HttpClientHandler { AllowAutoRedirect = false }) { Timeout = TimeSpan.FromSeconds(12) };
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

    public async Task Login(string url, string password)
    {
        Address = Normalize(url);
        Token = "";
        Token = (await Call("login", new { Password = password }))!["token"]!.ToString();
        await Refresh();
    }
    public async Task Refresh() => Settings = (await Call("settings"))!.AsObject();
    public async Task Save(JsonObject next)
    {
        next["Device"] = "Windows";
        Settings = (await Call("settings", next))!.AsObject();
    }
    public async Task End(string id, string outcome)
    {
        try { await Call(outcome == "cancel" ? "cancel" : "confirm", new { ID = id, Outcome = outcome }); }
        catch (Exception) { /* A failed acknowledgement must never repeat the paste. */ }
    }
    public string StyleId(string name) => (Settings["Styles"] as JsonObject)?.FirstOrDefault(x => x.Value?["Name"]?.ToString() == name).Key ?? name;
    public string[] Styles => new[] {"自然","正式","简洁","结构化"}.Concat((Settings["Styles"] as JsonObject ?? new()).Select(x => x.Value!["Name"]!.ToString())).ToArray();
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
    private Channel<(byte[] data, WebSocketMessageType kind)>? frames;
    private ClientWebSocket? socket;
    private readonly CancellationTokenSource cancel = new();
    private int generation, retries;
    private bool offline, terminal;
    private DateTime limit = DateTime.MaxValue;
    public event Action<string,string,string>? Update;
    private string Start(bool file) => JsonSerializer.Serialize(new { ID=Id, Mode=Editing?"edit":"dictate", Selection=Selected, Style=style, Format=format, File=file });
    public void Begin()
    {
        _ = Decode(server.Settings["Language"]?.ToString() ?? "zh-Hans");
        _ = Stream(false);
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
            if (!offline && frames?.Writer.TryWrite((bytes,WebSocketMessageType.Binary)) != true) Lose();
        }
    }
    public void Style(string id,string mode)
    {
        style=id; format=mode;
        if (!offline) Send(new {Kind="style",Text=Start(false)});
    }
    void Send(object ev)
    {
        if (!terminal && frames?.Writer.TryWrite((JsonSerializer.SerializeToUtf8Bytes(ev),WebSocketMessageType.Text))!=true) Lose();
    }
    public void Stop()
    {
        if (Stopped || terminal) return;
        Stopped=true;
        localFrames.Writer.TryComplete();
        if (offline) _=Recover();
        else {limit=DateTime.UtcNow.AddSeconds(20);Send(new {Kind="stop"});}
    }
    public void Watch()
    {
        if (!terminal && !offline && DateTime.UtcNow>limit) Lose();
    }
    public void Retry()
    {
        if (offline) { retries=0; _=Recover(); }
        else { limit=DateTime.UtcNow.AddSeconds(100); Style(style,format); }
    }
    private void Lose(bool manual=false)
    {
        if (offline || terminal) return;
        offline=true;
        generation++;
        try{socket?.Abort();}catch(ObjectDisposedException){}
        frames?.Writer.TryComplete();
        if (manual) return;
        Update?.Invoke("offline","实时流中断，录完后恢复","");
        if(Stopped) _=Recover();
    }
    private async Task Recover()
    {
        if (++retries>3) { Update?.Invoke("retry","网络未恢复，录音仅暂存在本机","");return; }
        var current=generation;
        await Task.Delay(400*retries);
        if(current!=generation || terminal || !offline) return;
        offline=false;
        Update?.Invoke("recovering","正在恢复完整录音","");
        limit=DateTime.UtcNow.AddSeconds(100);
        await Stream(true);
    }
    private async Task Stream(bool file)
    {
        int serial=++generation;
        using var ws=new ClientWebSocket();
        socket=ws;
        var q=Channel.CreateBounded<(byte[],WebSocketMessageType)>(128);
        frames=q;
        var ct=cancel.Token;
        async Task Pump()
        {
            try
            {
                if (file)
                {
                    var all=pcm.ToArray();
                    for(int p=0;p<all.Length;p+=65536)
                        await ws.SendAsync(all.AsMemory(p,Math.Min(65536,all.Length-p)), WebSocketMessageType.Binary,true,ct);
                    await ws.SendAsync(JsonSerializer.SerializeToUtf8Bytes(new {Kind="stop"}).AsMemory(),WebSocketMessageType.Text,true,ct);
                }
                await foreach (var (data,kind) in q.Reader.ReadAllAsync(ct)) await ws.SendAsync(data.AsMemory(),kind,true,ct);
            }
            catch(Exception){if(serial==generation) Lose();}
        }
        try
        {
            ws.Options.SetRequestHeader("Authorization","Bearer "+server.Token);
            using var dial=CancellationTokenSource.CreateLinkedTokenSource(ct);
            dial.CancelAfter(TimeSpan.FromSeconds(7));
            await ws.ConnectAsync(new Uri("ws"+server.Address[4..]+"/api/speech"),dial.Token);
            await ws.SendAsync(Encoding.UTF8.GetBytes(Start(file)).AsMemory(),WebSocketMessageType.Text,true,ct);
            _=Pump();
            byte[] buffer=new byte[1048576];
            while(serial==generation)
            {
                int size=0;
                ValueWebSocketReceiveResult r;
                do {
                    r=await ws.ReceiveAsync(buffer.AsMemory(size),ct);
                    if(r.MessageType==WebSocketMessageType.Close || (size+=r.Count)>=buffer.Length) throw new IOException();
                }while(!r.EndOfMessage);
                if(serial!=generation) return;
                var ev=JsonNode.Parse(buffer.AsSpan(0,size))!;
                string kind=ev["Kind"]!.ToString(),text=ev["Text"]?.ToString()??"",src=ev["Source"]?.ToString()??"";
                if(kind is "recover" or "busy"){Lose();return;}
                if(kind=="fileFailed"){Lose(true);kind="retry";}
                if(kind=="retry")limit=DateTime.MaxValue;
                else if(Stopped && (file || kind is "preview" or "editing"))limit=DateTime.UtcNow.AddSeconds(100);
                if(kind is "asr" or "editing")Raw=text;
                if(kind=="segment"){Source=src;Accepted=text;}
                if(kind is "error" or "empty" or "result") {terminal=true;limit=DateTime.MaxValue;generation++;q.Writer.TryComplete();}
                Update?.Invoke(kind,text,src);
                if(terminal||offline)return;
            }
        }
        catch(Exception){if(serial==generation)Lose();}
        finally{q.Writer.TryComplete();}
    }
    public void Finish(string outcome)
    {
        generation++; terminal=true;
        cancel.Cancel(); localFrames.Writer.TryComplete();frames?.Writer.TryComplete();
        socket?.Dispose();pcm.SetLength(0);
        _=server.End(Id,outcome);
    }
}
