using System.Diagnostics;
using System.Security.Cryptography;
using System.Text.Json.Nodes;
using System.Text.RegularExpressions;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Win32;

namespace SayIt;

internal sealed record DesktopRelease(string Tag, long Size, string Digest)
{
    private const string Package="Say-It-Windows-x64-Setup.exe";
    private const string Latest="https://api.github.com/repos/Uniseem/say-it/releases/latest";
    private static readonly HttpClient Http = new(new HttpClientHandler{UseCookies=false}) { Timeout=TimeSpan.FromSeconds(20) };
    public static Version Current => typeof(DesktopRelease).Assembly.GetName().Version!;

    internal static DesktopRelease? Candidate(JsonNode doc,Version current)
    {
        var tag=doc["tag_name"]?.ToString();
        if(doc["draft"]?.GetValue<bool>()!=false || doc["prerelease"]?.GetValue<bool>()!=false ||
           tag==null || !Regex.IsMatch(tag,@"\Av(0|[1-9][0-9]{0,8})(\.(0|[1-9][0-9]{0,8})){2}\z") ||
           !Version.TryParse(tag[1..],out var next) || next<=current || doc["assets"] is not JsonArray assets)return null;
        foreach(var asset in assets.OfType<JsonObject>()){
            if(asset["name"]?.ToString()!=Package || asset["state"]?.ToString()!="uploaded")continue;
            var digest=asset["digest"]?.ToString()??"";
            var size=asset["size"]?.GetValue<long>()??0;
            if(Regex.IsMatch(digest,@"\Asha256:[a-f0-9]{64}\z") && size>0 && size<=1073741824)
                return new(tag,size,digest[7..]);
        }
        return null;
    }

    public static async Task<DesktopRelease?> LatestStable()
    {
        using var request=new HttpRequestMessage(HttpMethod.Get,Latest);
        request.Headers.UserAgent.ParseAdd("Say-It-Windows");
        using var response=await Http.SendAsync(request);
        response.EnsureSuccessStatusCode();
        return Candidate(JsonNode.Parse(await response.Content.ReadAsByteArrayAsync())!,Current);
    }

    internal async Task VerifyCopy(Stream source,Stream destination,IProgress<int> progress,CancellationToken token)
    {
        using var hash=IncrementalHash.CreateHash(HashAlgorithmName.SHA256);
        var buffer=new byte[131072];
        long bytes=0;
        int previous=-1;
        while(true){
            int n=await source.ReadAsync(buffer,token).ConfigureAwait(false);
            if(n==0)break;
            bytes+=n;
            if(bytes>Size)throw new InvalidDataException();
            hash.AppendData(buffer,0,n);
            await destination.WriteAsync(buffer.AsMemory(0,n),token).ConfigureAwait(false);
            int percent=(int)(100*bytes/Size);
            if(percent!=previous){progress.Report(percent);previous=percent;}
        }
        if(bytes!=Size || !Convert.ToHexString(hash.GetHashAndReset()).Equals(Digest,StringComparison.OrdinalIgnoreCase))
            throw new InvalidDataException("Installer verification failed");
    }

    public async Task<string> Download(IProgress<int> progress,CancellationToken token)
    {
        using var timeout=CancellationTokenSource.CreateLinkedTokenSource(token);
        timeout.CancelAfter(TimeSpan.FromMinutes(20));
        var ct=timeout.Token;
        var uri=$"https://github.com/Uniseem/say-it/releases/download/{Tag}/{Package}";
        using var result=await Http.GetAsync(uri,HttpCompletionOption.ResponseHeadersRead,ct);
        result.EnsureSuccessStatusCode();
        var folder=Directory.CreateTempSubdirectory("say-it-update-").FullName;
        var path=Path.Combine(folder,Package);
        try{
            await using var source=await result.Content.ReadAsStreamAsync(ct);
            await using var file=new FileStream(path,FileMode.CreateNew,FileAccess.Write,FileShare.None,131072,true);
            await VerifyCopy(source,file,progress,ct);
            return path;
        }catch{
            TryRemove(path);
            throw;
        }
    }
    internal static void TryRemove(string path)
    {
        try{ File.Delete(path);Directory.Delete(Path.GetDirectoryName(path)!); }catch(IOException){}catch(UnauthorizedAccessException){}
    }
    internal static void Launch(string path)
    {
        var root=Path.TrimEndingDirectorySeparator(AppContext.BaseDirectory);
        const string uninstall=@"HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Uninstall\Uniseem.SayIt_is1";
        var installed=Registry.GetValue(uninstall,"InstallLocation",null) as string;
        bool portable=string.IsNullOrEmpty(installed) || !root.Equals(Path.TrimEndingDirectorySeparator(installed),StringComparison.OrdinalIgnoreCase);
        var start=new ProcessStartInfo(path){UseShellExecute=true};
        foreach(var argument in new[]{"/SP-","/SILENT","/NORESTART","/SAYITUPDATE=1","/DIR="+root})
            start.ArgumentList.Add(argument);
        if(portable)start.ArgumentList.Add("/SAYITPORTABLE=1");
        if(Process.Start(start)==null)throw new IOException("Cannot start installer");
    }
}

internal sealed partial class Desktop
{
    private readonly DispatcherTimer updateTimer=new(){Interval=TimeSpan.FromHours(24)};
    private DesktopRelease? nextRelease;
    private CancellationTokenSource? transfer;
    private Button? updateButton;
    private string updateLabel="";

    private async Task CheckRelease()
    {
        if(transfer!=null)return;
        try{
            var next=await DesktopRelease.LatestStable();
            if(transfer!=null)return;
            nextRelease=next;
            updateTimer.Interval=TimeSpan.FromHours(24);
            SetUpdateLabel(next==null ? "" : "更新到 "+next.Tag);
        }catch{updateTimer.Interval=TimeSpan.FromHours(1);}
    }
    private void SetUpdateLabel(string text)
    {
        updateLabel=text;
        if(updateButton==null)return;
        updateButton.Content=text;
        updateButton.Visibility=text=="" ? Visibility.Collapsed : Visibility.Visible;
    }
    private bool ReadyToUpdate()=>session==null && !busy && test==null && prefDraft==Pref &&
        page is not ("编辑风格" or "同步冲突" or "本地模式");
    private async void UpdateClick()
    {
        if(transfer!=null){transfer.Cancel();return;}
        if(nextRelease is not {} release)return;
        if(!ReadyToUpdate()){Status("请先结束听写或测试并保存设置。");return;}
        if(!await Confirm("更新到 "+release.Tag+"？","下载并校验后，Say It 将退出并运行更新安装程序，完成后自动重启。","下载并更新"))return;
        using var job=new CancellationTokenSource();
        transfer=job;
        SetUpdateLabel("下载 0%    取消");
        string? installer=null;
        try{
            var progress=new Progress<int>(n=>{if(transfer==job)SetUpdateLabel($"下载 {n}%    取消");});
            installer=await release.Download(progress,job.Token);
            job.Token.ThrowIfCancellationRequested();
            if(quitting || !ReadyToUpdate()){
                Status("请先结束听写并保存设置，再重新更新。");
                SetUpdateLabel("更新到 "+release.Tag);
                return;
            }
            DesktopRelease.Launch(installer);
            installer=null;
            Cleanup();Close();
        }catch(OperationCanceledException)when(job.IsCancellationRequested){
            SetUpdateLabel("更新到 "+release.Tag);
        }catch{
            SetUpdateLabel("重试更新");
            Status("未完成更新，请重试或从 GitHub 发行页手动安装。",true);
        }finally{
            if(installer!=null)DesktopRelease.TryRemove(installer);
            transfer=null;
        }
    }
}
