using System.Net.Http.Headers;
using System.Net.WebSockets;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;
using System.Text.RegularExpressions;
using System.Threading.Channels;

namespace SayIt;

internal sealed record Models(string ASRKey="", string Region="cn-beijing", string Workspace="",
    string Base="https://api.deepseek.com", string Model="deepseek-flash", string LLMKey="",
    string StreamModel="qwen-audio-4-asr-streaming", string FileModel="qwen-audio-4-asr",
    string StreamURL="", string FileURL="")
{
    private string Host => Workspace!="" ? $"{Workspace}.{Region}.maas.aliyuncs.com" :
        Region=="cn-beijing" ? "dashscope.aliyuncs.com" : "dashscope-intl.aliyuncs.com";
    [System.Text.Json.Serialization.JsonIgnore]
    public string StreamEndpoint => StreamURL=="" ? "wss://"+Host+"/api-ws/v1/inference" : StreamURL;
    [System.Text.Json.Serialization.JsonIgnore]
    public string FileEndpoint => FileURL=="" ? "https://"+Host+"/api/v1/services/aigc/multimodal-generation/generation" : FileURL;
    [System.Text.Json.Serialization.JsonIgnore]
    public string ChatEndpoint => ChatURL(Base.TrimEnd('/'));
    private static string ChatURL(string url) => url.EndsWith("/chat/completions",StringComparison.Ordinal) ? url : url+"/chat/completions";

    public void Validate()
    {
        static bool Endpoint(string raw,string plain,string secure) =>
            Uri.TryCreate(raw,UriKind.Absolute,out var uri) && !raw.Any(char.IsWhiteSpace) &&
            (uri.Scheme==plain || uri.Scheme==secure) && uri.Host!="" && uri.Port>0 &&
            uri.UserInfo=="" && uri.Query=="" && uri.Fragment=="";
        if (string.IsNullOrWhiteSpace(ASRKey) || string.IsNullOrWhiteSpace(StreamModel) || string.IsNullOrWhiteSpace(FileModel))
            throw new InvalidOperationException("请填写百炼密钥、实时模型和文件模型名称。");
        if (Region is not ("cn-beijing" or "ap-southeast-1") || !Regex.IsMatch(Workspace,@"\A[a-zA-Z0-9-]{0,64}\z") ||
            !Endpoint(StreamEndpoint,"ws","wss") || !Endpoint(FileEndpoint,"http","https"))
            throw new InvalidOperationException("请检查百炼地域、工作空间和识别端点。");
        if (string.IsNullOrWhiteSpace(Model) || !Endpoint(Base,"http","https"))
            throw new InvalidOperationException("请检查 DeepSeek 接口地址和模型名称。");
        if (new Uri(Base).Host=="api.deepseek.com" && string.IsNullOrWhiteSpace(LLMKey))
            throw new InvalidOperationException("请填写 DeepSeek API Key。");
    }
}

internal sealed class Providers(Models c)
{
    [DllImport("SayItSystem")] static extern int say_cut(byte[] input, int bytes, int limit);
    [DllImport("SayItSystem")] static extern int say_voiced(byte[] input, int bytes);
    [DllImport("SayItSystem")] static extern int say_flac(byte[] input,int bytes,[Out] byte[] output,int capacity);
    public static bool Voiced(byte[] data) => say_voiced(data,data.Length)!=0;
    private static readonly HttpClient client=new(new HttpClientHandler{AllowAutoRedirect=false});
    internal static readonly Dictionary<string,string> prompts=JsonSerializer.Deserialize<Dictionary<string,string>>(
        File.ReadAllBytes(Path.Combine(AppContext.BaseDirectory,"editor.json")))!;
    public static void Check()
    {
        var data=new byte[32000];
        var flac=new byte[36096];
        if (Voiced(data) || say_cut(data,data.Length,1600000)!=data.Length || say_flac(data,data.Length,flac,flac.Length)<=32000 ||
            Encoding.ASCII.GetString(flac,0,4)!="fLaC" || prompts["dictate"]=="" || Join("a","[[APPEND]]b",true)!="ab")
            throw new InvalidDataException("Invalid desktop resources");
    }

    public async Task<string> Stream(ChannelReader<byte[]> frames, Action<string,bool> update,CancellationToken ct)
    {
        c.Validate();
        using var ws=new ClientWebSocket();
        using var life=CancellationTokenSource.CreateLinkedTokenSource(ct);
        var token=life.Token;
        ws.Options.SetRequestHeader("Authorization","Bearer "+c.ASRKey);
        var id=Guid.NewGuid().ToString("N");
        Task Send(string action,object payload) => ws.SendAsync(new ArraySegment<byte>(JsonSerializer.SerializeToUtf8Bytes(
            new { header=new { action, task_id=id, streaming="duplex" }, payload })),WebSocketMessageType.Text,true,token);
        async Task<JsonNode> Read()
        {
            var buf=new byte[8192];
            using var body=new MemoryStream();
            while (true)
            {
                var r=await ws.ReceiveAsync(new ArraySegment<byte>(buf),token);
                if (r.MessageType==WebSocketMessageType.Close || body.Length>1048576) throw new InvalidDataException();
                body.Write(buf,0,r.Count);
                if (r.EndOfMessage) break;
            }
            var msg=JsonNode.Parse(body.ToArray())!;
            if (msg["header"]?["task_id"]?.ToString()!=id) throw new InvalidDataException();
            return msg;
        }
        async Task Pump()
        {
            try
            {
                await foreach (var chunk in frames.ReadAllAsync(token))
                    await ws.SendAsync(new ArraySegment<byte>(chunk),WebSocketMessageType.Binary,true,token);
                await Send("finish-task",new {input=new{}});
            }
            catch { ws.Abort(); throw; }
        }
        life.CancelAfter(15000);
        await ws.ConnectAsync(new Uri(c.StreamEndpoint),token);
        await Send("run-task",new {task_group="audio",task="asr",function="recognition",model=c.StreamModel,
            parameters=new {format="pcm",sample_rate=16000},input=new{}});
        if ((await Read())["header"]?["event"]?.ToString()!="task-started") throw new InvalidDataException();
        life.CancelAfter(Timeout.Infinite);
        var sender=Pump();
        int last=0;
        bool pending=false;
        string raw="";
        try
        {
            while (true)
            {
                var msg=await Read();
                var kind=msg["header"]?["event"]?.ToString();
                if (kind=="task-finished")
                {
                    if (pending || !sender.IsCompleted) throw new InvalidDataException();
                    await sender;
                    return raw;
                }
                if (kind=="task-failed") throw new InvalidDataException();
                var s=msg["payload"]?["output"]?["sentence"];
                if (kind!="result-generated" || s==null || s["heartbeat"]?.GetValue<bool>()==true) continue;
                var number=s["sentence_id"]!.GetValue<int>();
                if (number<=last) continue;
                var text=s["text"]?.ToString()??"";
                bool end=s["sentence_end"]?.GetValue<bool>()==true;
                if (number!=last+1 || end && text=="" && pending) throw new InvalidDataException();
                if (end) { last=number;pending=false;raw+=text; }
                else if (text!="") pending=true;
                if (text!="") update(end?raw:raw+text,end);
            }
        }
        finally { life.Cancel(); try { await sender; } catch when(token.IsCancellationRequested) {} }
    }

    private async Task Events(string url,object body,bool audio,Action<JsonNode> receive,CancellationToken ct)
    {
        using var deadline=CancellationTokenSource.CreateLinkedTokenSource(ct);
        deadline.CancelAfter(90000);
        var token=deadline.Token;
        using var request=new HttpRequestMessage(HttpMethod.Post,url);
        request.Content=new StringContent(JsonSerializer.Serialize(body),Encoding.UTF8,"application/json");
        request.Headers.UserAgent.ParseAdd("SayIt/0.1");
        request.Headers.Accept.ParseAdd("text/event-stream");
        var key=audio?c.ASRKey:c.LLMKey;
        if (key!="") request.Headers.Authorization=new AuthenticationHeaderValue("Bearer",key);
        if (audio) request.Headers.Add("X-DashScope-SSE","enable");
        using var response=await client.SendAsync(request,HttpCompletionOption.ResponseHeadersRead,token);
        if (!response.IsSuccessStatusCode)
        {
            if (audio && (int)response.StatusCode is 400 or 413)
            {
                if ((await response.Content.ReadAsStringAsync(token)).Contains("ASR_RESPONSE_HAVE_NO_WORDS")) return;
                throw new InvalidDataException();
            }
            response.EnsureSuccessStatusCode();
        }
        using var reader=new StreamReader(await response.Content.ReadAsStreamAsync(token));
        void Accept(string data)
        {
            var v=JsonNode.Parse(data)!;
            if (v["error"]!=null || v["code"]!=null) throw new InvalidDataException();
            receive(v);
        }
        if (response.Content.Headers.ContentType?.MediaType=="application/json") Accept(await reader.ReadToEndAsync(token));
        else while (await reader.ReadLineAsync(token) is string line)
        {
            if (!line.StartsWith("data:")) continue;
            var data=line[5..].Trim();
            if (data=="[DONE]") break;
            if (data!="") Accept(data);
        }
    }

    public async Task<string> Recover(byte[] pcm,Action<string,bool> update,CancellationToken ct)
    {
        c.Validate();
        string raw="";
        async Task Part(byte[] data,int limit,bool retry)
        {
            while (data.Length>0)
            {
                ct.ThrowIfCancellationRequested();
                int n=say_cut(data,data.Length,limit);
                var bytes=data[..n];
                data=data[n..];
                if (bytes.All(x=>x==0)) continue;
                var encoded=new byte[n+4096];
                int size=await Task.Run(()=>say_flac(bytes,n,encoded,encoded.Length),ct);
                if (size<=0) throw new InvalidDataException();
                var content=new { type="input_audio",input_audio=new { data="data:audio/flac;base64,"+Convert.ToBase64String(encoded,0,size) }};
                var body=new { model=c.FileModel, parameters=new { format="flac",sample_rate="16000" },
                    input=new {messages=new[]{ new { role="user", content=new[]{content} } }} };
                string last="";
                try
                {
                    await Events(c.FileEndpoint,body,true,v=>{
                        var text=v["text"]?.ToString()??v["output"]?["text"]?.ToString()??"";
                        if (text.Length>Math.Max(160,n*25/32000)) throw new InvalidDataException();
                        if (text!="") last=text;
                    },ct);
                    if (last=="" && Voiced(bytes)) throw new InvalidDataException();
                    raw+=last;
                    if (last!="") update(raw,false);
                }
                catch (InvalidDataException) when (retry && n>384000) { await Part(bytes,(n+3)/4*2,false); }
            }
        }
        await Part(pcm,1600000,true);
        return raw;
    }

    private static string? Join(string prior,string draft,bool segmented)
    {
        if (!segmented) return draft;
        var text=draft.TrimStart();
        if (text.StartsWith("[[REVISE]]")) return text[10..].TrimStart('\r','\n');
        if (text.StartsWith("[[APPEND]]")) return prior+text[10..].TrimStart('\r','\n');
        return null;
    }
    public async Task<string> Rewrite(JsonObject settings,string selected,string style,string format,string raw,string source,
        string prior,Action<string> preview,CancellationToken ct)
    {
        string P(string k)=>prompts[k];
        var words=(settings["Terms"] as JsonArray??new()).Where(t=>t?["Enabled"]?.GetValue<bool>()==true).Select(t=>t!["Word"]!.ToString()).ToArray();
        var id=style=="custom:文言文"?"文言文":style;
        string instruction=Service.Presets.Contains(style)?P(style):settings["Styles"]?[id]?["Instruction"]?.ToString()??P("正式");
        var input=new Dictionary<string,object>{{"style",instruction},{"format",format},{"dictionary",words},{"preferences",settings["Preferences"]?.ToString()??""}};
        input[selected==""?"speaker_locale":"language"]=settings["Language"]?.ToString()??"zh-Hans";
        var sys=P("plainPrompt")+P("basePrompt");
        bool segment=false;
        if (selected!="")
        {
            sys+=P("edit");
            input["selected_text"]=selected;
            input["spoken_instruction"]=raw;
        }
        else
        {
            var rules=P("basePrompt")+P("dictate")+P("correctionPrompt");
            sys=P("plainPrompt")+rules;
            input["transcript"]=raw;
            if (source!="" && prior!="" && raw.StartsWith(source,StringComparison.Ordinal))
            {
                string suffix=raw[source.Length..];
                input["new_speech"]=suffix;
                if (Regex.IsMatch(suffix,P("spokenNumber")) && Regex.IsMatch(source,P("spokenNumber")) &&
                    (Regex.IsMatch(suffix,P("correctionCue")) || Regex.IsMatch(source,P("correctionCue")))) sys+=P("recalculationPrompt");
                else
                {
                    segment=true;
                    input["accepted_source"]=source;
                    input["accepted_output"]=prior;
                    sys=rules+" "+P("segmentPrompt");
                }
            }
            if (words.Length>0) sys+=" Use dictionary spellings for plausible sound-alikes only. Never insert unspoken terms.";
        }
        var reminder=selected!=""?P("selectionReminder"):P("dictationReminder")+(segment?P("revisionReminder"):"");
        if (selected=="" && Service.Presets.Contains(style)) reminder+=" "+P("stylePrompt")+instruction;
        var messages=new[]{new {role="system",content=sys},new {role="user",content=JsonSerializer.Serialize(input,new JsonSerializerOptions{Encoder=System.Text.Encodings.Web.JavaScriptEncoder.UnsafeRelaxedJsonEscaping})+reminder}};
        var body=new Dictionary<string,object>{{"model",c.Model},{"messages",messages},{"temperature",0},{"stream",true}};
        if (c.Base.StartsWith("https://dashscope.aliyuncs.com/")) body["enable_thinking"]=false;
        else body["thinking"]=new {type="disabled"};
        string draft="";
        bool done=false;
        await Events(c.ChatEndpoint,body,false,v=>{
            if (v["choices"] is not JsonArray choices || choices.Count==0) return;
            var choice=choices[0]!;
            var delta=choice["delta"]??choice["message"];
            draft+=delta?["content"]?.ToString();
            if (choice["finish_reason"]?.ToString()=="stop") done=true;
            if (Join(prior,draft,segment) is {Length:>0} text) preview(text);
        },ct);
        if (!done) throw new InvalidDataException();
        var result=Join(prior,draft,segment);
        if (segment && result==null) return await Rewrite(settings,selected,style,format,raw,"","",preview,ct);
        if (string.IsNullOrWhiteSpace(result)) throw new InvalidDataException();
        return result;
    }
}
