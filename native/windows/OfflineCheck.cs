using System.Runtime.CompilerServices;

namespace SayIt;

// Run the packaged binary in a service session before WinUI opens a desktop.
internal static class OfflineCheck
{
    [ModuleInitializer]
    internal static void Check()
    {
        if (!Environment.GetCommandLineArgs().Contains("--verify-offline")) return;
        try
        {
            Desktop.CheckRuntime();
            Environment.Exit(0);
        }
        catch (Exception error)
        {
            Console.Error.WriteLine(error);
            Environment.Exit(1);
        }
    }
}
