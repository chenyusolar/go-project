Add-Type @"
using System;
using System.Runtime.InteropServices;

public class Window {
    [DllImport("user32.dll")]
    public static extern bool MoveWindow(IntPtr hWnd, int X, int Y, int nWidth, int nHeight, bool bRepaint);
    
    [DllImport("user32.dll")]
    public static extern bool SetWindowPos(IntPtr hWnd, IntPtr hWndInsertAfter, int X, int Y, int cx, int cy, uint uFlags);
    
    [DllImport("user32.dll")]
    public static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);
}
"@

$null = [Window]

function Move-Window {
    param($Handle, $X, $Y, $Width, $Height)
    [Window]::MoveWindow($Handle, $X, $Y, $Width, $Height, $true)
}

function Set-WindowPosition {
    param($ProcessName, $X, $Y, $Width, $Height)
    
    $process = Get-Process -Name $ProcessName -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($process -and $process.MainWindowHandle) {
        [Window]::MoveWindow($process.MainWindowHandle, $X, $Y, $Width, $Height, $true)
        return $true
    }
    return $false
}

# 左侧程序窗口
$consolePid = $PID
$consoleProcess = Get-Process -Id $consolePid
if ($consoleProcess.MainWindowHandle) {
    [Window]::MoveWindow($consoleProcess.MainWindowHandle, 0, 0, 960, 1080, $true)
}

# 右侧Chrome窗口
Set-WindowPosition -ProcessName "chrome" -X 960 -Y 0 -Width 960 -Height 1080
