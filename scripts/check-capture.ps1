# Interactive desktop regression test. Samples a solid backdrop without saving screenshots.
param([string]$Exe = 'bin/Voicer.exe')
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public class VoicerWindowProbe {
 public delegate bool Callback(IntPtr h, IntPtr p);
 [DllImport("user32.dll")] static extern bool EnumWindows(Callback callback,IntPtr p);
 [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h,out uint id);
 [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
 [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr h,System.Text.StringBuilder buf,int max);
 [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint msg,IntPtr w,IntPtr l);
 [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h,out Rect r);
 struct Rect {public int l,t,r,b;}
 [DllImport("user32.dll")] public static extern IntPtr SetThreadDpiAwarenessContext(IntPtr c);
 // Wails registers its first tray item with ID 1 on a message-only window.
 [StructLayout(LayoutKind.Sequential)]
 struct Icon {public int size; public IntPtr hwnd; public uint id; public Guid guid;}
 [DllImport("shell32.dll")] static extern int Shell_NotifyIconGetRect(ref Icon key, [Out] int[] rect);
 [DllImport("user32.dll")] static extern IntPtr FindWindowEx(IntPtr parent,IntPtr after,string cls,string title);
 public static IntPtr Tray(uint pid) {
    IntPtr h=IntPtr.Zero;
    while ((h=FindWindowEx(new IntPtr(-3),h,null,null))!=IntPtr.Zero) {
        uint id;
        GetWindowThreadProcessId(h,out id);
        if(id==pid && Present(h)) return h;
    }
    return IntPtr.Zero;
 }
 public static bool Present(IntPtr h) {
    Icon k=new Icon{size=Marshal.SizeOf(typeof(Icon)),hwnd=h,id=1};
    return Shell_NotifyIconGetRect(ref k,new int[4])>=0;
 }
 public static IntPtr Window, Dispatcher;
 public static int X,Y,W,H;
 public static void Find(uint pid) {
    EnumWindows((h,p) => {
        uint id;
        GetWindowThreadProcessId(h,out id);
        if(id!=pid) return true;
        var s=new System.Text.StringBuilder(256);
        GetWindowText(h,s,256);
        if(s.ToString()=="__wails_hidden_mainthread") Dispatcher=h;
        if(s.ToString()=="Voicer") {
            Window=h;
            Rect r;
            GetWindowRect(h,out r);
            X=r.l; Y=r.t; W=r.r-r.l; H=r.b-r.t;
        }
        return true;
    },IntPtr.Zero);
 }
}
'@

$start = [Diagnostics.ProcessStartInfo]::new((Resolve-Path $Exe).Path)
$start.UseShellExecute = $false
$start.CreateNoWindow = $true
$start.Environment['VOICER_KEYCHAIN_DISABLED'] = '1'
$start.Environment['VOICER_AUTOSTART_LISTEN'] = '0'
$start.Environment['VOICER_AUTOSTART_ASK'] = ''
$start.Environment['VOICER_CONFIG_DIR'] = Join-Path $PSScriptRoot '../bin/capture-test'
$start.Environment['WEBVIEW2_USER_DATA_FOLDER'] = Join-Path $PSScriptRoot '../bin/capture-test/webview'
$process = [Diagnostics.Process]::Start($start)
$dpi = [VoicerWindowProbe]::SetThreadDpiAwarenessContext([IntPtr](-4))
$form = $null
try {
    Start-Sleep -Seconds 5
    [VoicerWindowProbe]::Find($process.Id)
    if (![VoicerWindowProbe]::IsWindowVisible([VoicerWindowProbe]::Window)) { throw 'Startup failed' }
    $tray = [VoicerWindowProbe]::Tray($process.Id)
    if (!$tray) { throw 'Tray icon not registered' }
    $form = [Windows.Forms.Form]::new()
    $form.FormBorderStyle = 'None'
    $form.ShowInTaskbar = $false
    $form.StartPosition = 'Manual'
    $form.Bounds = [Drawing.Rectangle]::new([VoicerWindowProbe]::X,[VoicerWindowProbe]::Y,[VoicerWindowProbe]::W,[VoicerWindowProbe]::H)
    $form.BackColor = [Drawing.Color]::FromArgb(68,150,192)
    $form.Show()
    $form.Location = [Drawing.Point]::new([VoicerWindowProbe]::X,[VoicerWindowProbe]::Y)
    foreach ($step in 0..6) {
        $form.Refresh()
        [Windows.Forms.Application]::DoEvents()
        Start-Sleep -Milliseconds 850
        $visible = [VoicerWindowProbe]::IsWindowVisible([VoicerWindowProbe]::Window)
        if ($visible -ne ($step % 2 -eq 0)) { throw "Unexpected visibility at step $step" }
        $bmp = [Drawing.Bitmap]::new($form.Width,$form.Height)
        $graphics = [Drawing.Graphics]::FromImage($bmp)
        try {
            $graphics.CopyFromScreen($form.Left,$form.Top,0,0,$form.Size)
            for ($x=5; $x -lt $bmp.Width-5; $x+=5) {
                for ($y=5; $y -lt $bmp.Height-5; $y+=5) {
                    if ($bmp.GetPixel($x,$y).ToArgb() -ne $form.BackColor.ToArgb()) {
                        throw "Backdrop obscured at step $step (visible=$visible)"
                    }
                }
            }
        } finally { $graphics.Dispose(); $bmp.Dispose() }
        Write-Output "Pass $step (visible=$visible)"
        if ($step -eq 1) {
            # A second launch must restore the protected overlay without replacing the icon.
            $copies = 1..4 | ForEach-Object { [Diagnostics.Process]::Start($start) }
            foreach ($copy in $copies) {
                try {
                    if (!$copy.WaitForExit(5000) -or $copy.ExitCode -ne 0) { throw 'Duplicate process failed to exit' }
                } finally { $copy.Dispose() }
            }
            if ($process.HasExited -or [VoicerWindowProbe]::Tray($process.Id) -ne $tray) {
                throw 'Original tray icon was lost'
            }
            continue
        }
        # WM_HOTKEY for the first registered shortcut (toggle), only in this test process.
        if ($step -lt 6 -and ![VoicerWindowProbe]::PostMessage([VoicerWindowProbe]::Dispatcher,0x0312,[IntPtr]::Zero,[IntPtr]::Zero)) {
            throw 'Cannot toggle overlay'
        }
    }
} finally {
    if ($form) { $form.Dispose() }
    $null = [VoicerWindowProbe]::SetThreadDpiAwarenessContext($dpi)
    if (!$process.HasExited) {
        # CloseMainWindow misses a hidden overlay. WM_CLOSE lets Wails remove the tray icon.
        [VoicerWindowProbe]::Find($process.Id)
        $null = [VoicerWindowProbe]::PostMessage([VoicerWindowProbe]::Window,0x0010,[IntPtr]::Zero,[IntPtr]::Zero)
        if (!$process.WaitForExit(8000)) { throw 'Voicer did not shut down normally' }
    }
    $process.Dispose()
    if ($tray -and [VoicerWindowProbe]::Present($tray)) { throw "Tray icon survived exit" }
}
