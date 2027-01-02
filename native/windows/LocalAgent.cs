using System.Diagnostics;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;

namespace SayIt;

internal sealed record LocalEdit(string Selection, string Raw, string Text, long Created)
{
    public static LocalEdit? Create(string mode,string outcome,string selected,string raw,string text)
    {
        if (mode!="edit" || outcome!="applied" || selected=="" || selected.Contains('\uFFFC') || raw=="" || text=="") return null;
        return new(selected,raw,text,DateTimeOffset.UtcNow.ToUnixTimeMilliseconds());
    }
}

internal sealed record Spelling(int position,string word);

internal static class LocalAgent
{
    public static void Check()
    {
        if (LocalEdit.Create("dictate","applied","a","b","c")!=null || LocalEdit.Create("edit","copy","a","b","c")!=null)
            throw new InvalidDataException("Unexpected learning eligibility");
        var first=LocalEdit.Create("edit","applied","Git tea","拼成 G I T E A","Gitea")!;
        var other=LocalEdit.Create("edit","applied","你好","翻译成英文","Hello")!;
        var batch=Enumerable.Repeat(other,9).Prepend(first).ToArray();
        Spelling[] items=[new(1,"Gitea"),new(1,"Gitea"),new(0,"Gitea"),new(2,"absent")];
        var before=new JsonArray(new JsonObject{["Word"]="Gitea",["Enabled"]=false});
        var learned=Apply(items,before,batch);
        if (learned.Count!=1 || learned[0]!["Count"]!.GetValue<int>()!=1 || learned[0]!["Enabled"]!.GetValue<bool>())
            throw new InvalidDataException("Invalid agent term");
        if (Environment.GetEnvironmentVariable("SAYIT_TEST_AGENT_BASE") is string url)
        {
            if (!new Uri(url).IsLoopback) throw new InvalidDataException();
            var cfg=new Models(ASRKey:"fixture",LLMKey:"fixture",Base:url);
            // The module initializer cannot wait on a continuation that needs this module.
            var proposals=Run(batch,cfg,CancellationToken.None);
            var result=Apply(proposals,new(),batch);
            if (result.Count!=1 || result[0]!["Word"]?.ToString()!="Gitea") throw new InvalidDataException("Isolated review failed");
        }
    }

    public static JsonArray Compact(JsonArray terms)
    {
        if (terms.Count<=200) return terms;
        return new JsonArray(terms.OrderByDescending(t=>t?["Count"]?.GetValue<int>()??0)
            .ThenByDescending(t=>t?["Updated"]?.GetValue<long>()??0)
            .ThenBy(t=>t?["Word"]?.ToString(),StringComparer.Ordinal)
            .Take(200).Select(t=>t!.DeepClone()).ToArray());
    }

    public static JsonArray Apply(Spelling[] items,JsonArray terms,LocalEdit[] batch)
    {
        if (batch.Length!=10) return terms;
        var result=terms.DeepClone().AsArray();
        var seen=new HashSet<Spelling>();
        var now=DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
        foreach (var item in items)
        {
            if (item.position is <1 or >10 || string.IsNullOrWhiteSpace(item.word)) continue;
            var row=batch[item.position-1];
            var word=item.word.Trim();
            if (word.EnumerateRunes().Count()>100 || !row.Text.Contains(word) || row.Selection.Contains(word) ||
                !seen.Add(new(item.position,word))) continue;
            var term=result.OfType<JsonObject>().FirstOrDefault(t=>t["Word"]?.ToString()==word);
            if (term==null)
            {
                term=new JsonObject { ["Word"]=word,["Enabled"]=true,["Origin"]="agent" };
                result.Add(term);
            }
            term["Count"]=(term["Count"]?.GetValue<int>()??0)+1;
            term["Updated"]=now;
        }
        return Compact(result);
    }

    public static Task<Spelling[]> Review(LocalEdit[] batch,Models models,CancellationToken token) =>
        Task.Run(()=>Run(batch,models,token),token);

    private static Spelling[] Run(LocalEdit[] batch,Models models,CancellationToken token)
    {
        if (batch.Length!=10) throw new InvalidDataException("Incomplete batch");
        using var timeout=CancellationTokenSource.CreateLinkedTokenSource(token);
        timeout.CancelAfter(TimeSpan.FromSeconds(90));
        var ct=timeout.Token;
        var path=Directory.CreateTempSubdirectory("sayit-review-").FullName;
        using var process=new Process();
        try
        {
            string Quote(string value)=>JsonSerializer.Serialize(value);
            string url=models.ChatEndpoint[..^"/chat/completions".Length];
            var config="model_provider = \"editor\"\nmodel = "+Quote(models.Model)+
                "\n[model_providers.editor]\nname = \"Say It\"\nwire_api = \"responses\"\nbase_url = "+Quote(url)+"\n";
            if (models.LLMKey!="") config+="env_key = \"SAYIT_EDITOR_KEY\"\n";
            File.WriteAllText(Path.Combine(path,"config.toml"),config);
            var start=new ProcessStartInfo(Path.Combine(AppContext.BaseDirectory,"codex.exe"),"app-server"){
                UseShellExecute=false,CreateNoWindow=true,WorkingDirectory=path,
                RedirectStandardInput=true,RedirectStandardOutput=true,RedirectStandardError=true,
                StandardInputEncoding=new UTF8Encoding(false),StandardOutputEncoding=Encoding.UTF8
            };
            start.Environment.Clear();
            start.Environment["SystemRoot"]=Environment.GetFolderPath(Environment.SpecialFolder.Windows);
            start.Environment["PATH"]=Environment.SystemDirectory;
            foreach (var key in new[]{"HOME","USERPROFILE","CODEX_HOME","TEMP","TMP","APPDATA","LOCALAPPDATA"}) start.Environment[key]=path;
            start.Environment["SAYIT_EDITOR_KEY"]=models.LLMKey;
            process.StartInfo=start;
            ct.ThrowIfCancellationRequested();
            process.Start();
            bool checking=Environment.GetCommandLineArgs().Contains("--verify-offline");
            if (checking) Console.Error.WriteLine("Started bundled Codex process");
            using var stop=ct.Register(()=>{try{process.Kill(true);}catch(InvalidOperationException){}});
            process.BeginErrorReadLine();
            var input=process.StandardInput;
            input.AutoFlush=true;
            input.WriteLine(Providers.prompts["agentInit"]);
            int stage=1;
            while (process.StandardOutput.ReadLine() is string line)
            {
                if (line.Length>2<<20) throw new InvalidDataException();
                var msg=JsonNode.Parse(line)!;
                if (msg["error"]!=null) throw new InvalidDataException();
                if (msg["method"]?.ToString() is string method)
                {
                    if (stage==3 && method=="item/tool/call" && msg["params"]?["tool"]?.ToString()=="submit_spellings" &&
                        msg["params"]?["arguments"]?["items"] is JsonArray entries)
                        return entries.Deserialize<Spelling[]>()!;
                    if (msg["id"]!=null || method=="turn/completed") throw new InvalidDataException();
                }
                else if (stage==1 && msg["id"]?.ToString()=="1")
                {
                    input.WriteLine("{\"method\":\"initialized\"}");
                    input.WriteLine(Providers.prompts["agentThread"]);
                    if (checking) Console.Error.WriteLine("Codex initialized");
                    stage=2;
                }
                else if (stage==2 && msg["id"]?.ToString()=="2")
                {
                    var result=msg["result"];
                    var id=result?["thread"]?["id"]?.ToString();
                    if (result?["isolatedDynamicTools"]?.GetValue<bool>()!=true || string.IsNullOrEmpty(id))
                        throw new InvalidDataException("Agent isolation unavailable");
                    var text=JsonSerializer.Serialize(batch.Select(r=>new {selected_text=r.Selection,asr_text=r.Raw,llm_text=r.Text}),
                        new JsonSerializerOptions {Encoder=System.Text.Encodings.Web.JavaScriptEncoder.UnsafeRelaxedJsonEscaping});
                    input.WriteLine(JsonSerializer.Serialize(new {method="turn/start",id=3,
                        @params=new {threadId=id,effort="none",input=new[]{new {type="text",text}}}}));
                    if (checking) Console.Error.WriteLine("Isolated review started");
                    stage=3;
                }
            }
            throw new InvalidDataException("Agent exited before review");
        }
        finally
        {
            try { if (!process.HasExited) process.Kill(true); process.WaitForExit(3000); } catch(InvalidOperationException) {}
            try { Directory.Delete(path,true); } catch(IOException) {}
        }
    }
}

internal sealed partial class Service
{
    private CancellationTokenSource? reviewer;
    private DateTimeOffset retryAt;
    public string AgentStatus { get; private set; }="";
    public void PauseReview()
    {
        reviewer?.Cancel();
        reviewer=null;
        retryAt=default;
        AgentStatus="";
    }
    public void RetryReview()
    {
        if (retryAt!=default && DateTimeOffset.UtcNow>=retryAt) _=Review();
    }
    public async Task Review(LocalEdit? edit=null,bool retry=false)
    {
        if (!Local) return;
        CancellationTokenSource? job=null;
        try
        {
            var rows=Device.Recent;
            if (edit!=null) rows=rows.Append(edit).ToArray();
            if (!rows.SequenceEqual(Device.Edits??[])) SaveDevice(Device with {Edits=rows});
            if (reviewer!=null || (!retry && DateTimeOffset.UtcNow<retryAt)) return;
            retryAt=default;
            while (rows.Length>=10)
            {
                job=reviewer=new CancellationTokenSource();
                AgentStatus="正在本机复核 10 次修改";
                var batch=rows.Take(10).ToArray();
                var cfg=Device.Models;
                var proposals=await LocalAgent.Review(batch,cfg,job.Token);
                if (job.IsCancellationRequested || !Local || cfg!=Device.Models) return;
                rows=Device.Recent;
                if (!rows.Take(10).SequenceEqual(batch)) throw new InvalidDataException();
                var settings=Settings.DeepClone().AsObject();
                var before=settings["Terms"] as JsonArray??new();
                var terms=LocalAgent.Apply(proposals,before,batch);
                bool changed=!JsonNode.DeepEquals(terms,before);
                if (changed)
                {
                    settings["Terms"]=terms;
                    settings["Rev"]=(settings["Rev"]?.GetValue<long>()??0)+1;
                    settings["Updated"]=DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
                }
                rows=rows.Skip(10).ToArray();
                SaveDevice(new(cfg,settings,Device.Pending||changed,rows));
                job.Dispose();
                job=reviewer=null;
            }
            AgentStatus=$"本机学习    已完成 {rows.Length} / 10 次修改";
        }
        catch(Exception)
        {
            if (job?.IsCancellationRequested==true) return;
            retryAt=DateTimeOffset.UtcNow.AddMinutes(5);
            AgentStatus="本机复核未完成，请检查 DeepSeek 的 Responses 支持。5 分钟后重试。";
        }
        finally
        {
            if (reviewer==job) reviewer=null;
            job?.Dispose();
        }
    }
}
