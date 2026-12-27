// Caston · Start the console executable without a console and report its exit code to Task Scheduler.
using System;
using System.Diagnostics;
using System.IO;

internal static class Launcher
{
    private static int Main()
    {
        string dir = AppDomain.CurrentDomain.BaseDirectory;
        var start = new ProcessStartInfo(Path.Combine(dir, "codex-feishu-bridge.exe"), "serve --background")
        {
            WorkingDirectory = dir,
            UseShellExecute = false,
            CreateNoWindow = true,
            // Caston: The receiver observes EOF when Task Scheduler terminates this launcher.
            RedirectStandardInput = true
        };
        try
        {
            using (var receiver = Process.Start(start))
            {
                receiver.WaitForExit();
                return receiver.ExitCode;
            }
        }
        catch (System.ComponentModel.Win32Exception e)
        {
            return e.NativeErrorCode;
        }
    }
}
