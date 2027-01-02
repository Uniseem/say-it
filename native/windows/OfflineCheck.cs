using System.Runtime.CompilerServices;

namespace SayIt;

// Run the packaged binary in a service session before WinUI opens a desktop.
internal static class OfflineCheck
{
    private static void VerifyRelease()
    {
        var release=System.Text.Json.Nodes.JsonNode.Parse("""
            {"tag_name":"v0.1.10","draft":false,"prerelease":false,
            "assets":[{"state":"uploaded","name":"Say-It-Windows-x64-Setup.exe","size":3,
            "digest":"sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"}]}
            """)!;
        var current=new Version("0.1.9");
        var asset=DesktopRelease.Candidate(release,current)??throw new InvalidDataException("Update not detected");
        if(DesktopRelease.Candidate(release,new Version("0.1.10.0"))!=null)throw new InvalidDataException("Same version detected");
        release["prerelease"]=true;
        if(DesktopRelease.Candidate(release,current)!=null)throw new InvalidDataException("Preview offered");
        release["prerelease"]=false;
        release["tag_name"]="v0.1.20/invalid";
        if(DesktopRelease.Candidate(release,current)!=null)throw new InvalidDataException("Invalid release tag");
        var progress=new Progress<int>();
        void Verify(string text) => asset.VerifyCopy(new MemoryStream(System.Text.Encoding.ASCII.GetBytes(text)),new MemoryStream(),progress,CancellationToken.None).GetAwaiter().GetResult();
        Verify("abc");
        foreach(var value in new[]{"ab","abd","abcd"}){
            try{Verify(value);}catch(InvalidDataException){continue;}
            throw new InvalidDataException("Bad update accepted");
        }
        Console.Error.WriteLine("PASS: stable update selection and installer verification");
    }

    [ModuleInitializer]
    internal static void Check()
    {
        if (!Environment.GetCommandLineArgs().Contains("--verify-offline")) return;
        try
        {
            Desktop.CheckRuntime();
            VerifyRelease();
            Environment.Exit(0);
        }
        catch (Exception error)
        {
            Console.Error.WriteLine(error);
            Environment.Exit(1);
        }
    }
}
