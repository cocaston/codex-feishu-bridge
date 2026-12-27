# Caston · Start the bridge at sign-in for the current Windows user.
param([switch]$Uninstall, [switch]$Activate, [switch]$DeferPairing)
$ErrorActionPreference = 'Stop'
$task = 'Codex-Feishu-Bridge'
$base = Join-Path $env:LOCALAPPDATA 'CodexFeishuBridge'
$exe = Join-Path $base 'codex-feishu-bridge.exe'
$service = Join-Path $base 'codex-feishu-bridge-service.exe'
$launcher = Join-Path $base 'codex-feishu-bridge-launcher.exe'
$config = Join-Path $env:USERPROFILE '.config/codex-feishu-bridge/config.json'
$installedScript = Join-Path $base 'install.ps1'

# Caston: Preserve registry type, raw variables and entries present before installation.
function Update-BridgePath([bool]$Remove) {
    $marker = Join-Path $base 'path-added'
    if ($Remove -and !(Test-Path -LiteralPath $marker)) { return }
    $key = Get-Item -LiteralPath 'HKCU:\Environment'
    $raw = $key.GetValue('Path', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    $kind = if ($null -eq $raw) { 'ExpandString' } else { $key.GetValueKind('Path') }
    $parts = [Collections.Generic.List[string]]::new()
    if ($raw) { $parts.AddRange([string[]]($raw -split ';')) }
    if ($Remove) {
        if ($parts.Remove($base)) {
            Set-ItemProperty -LiteralPath 'HKCU:\Environment' -Name Path -Type $kind -Value ($parts -join ';')
        }
        Remove-Item -LiteralPath $marker
        return
    }
    foreach ($item in $parts) {
        if ([Environment]::ExpandEnvironmentVariables($item.Trim().Trim('"')).TrimEnd('\') -eq $base) { return }
    }
    $parts.Add($base)
    Set-ItemProperty -LiteralPath 'HKCU:\Environment' -Name Path -Type $kind -Value ($parts -join ';')
    New-Item -ItemType File -Path $marker -Force | Out-Null
}

$existing = Get-ScheduledTask -TaskName $task -ErrorAction SilentlyContinue
function Stop-BridgeTask {
    if (-not $existing) { return }
    Stop-ScheduledTask -TaskName $task
    # Caston: The task can report Ready before Windows releases its executable.
    $deadline = (Get-Date).AddSeconds(30)
    while (Get-Process -Name codex-feishu-bridge,codex-feishu-bridge-service,codex-feishu-bridge-launcher -ErrorAction SilentlyContinue | Where-Object { $_.Path -in @($exe,$service,$launcher) }) {
        if ((Get-Date) -gt $deadline) { throw 'The background receiver is still stopping.' }
        Start-Sleep -Milliseconds 200
    }
}
if ($Uninstall) {
    Stop-BridgeTask
    if ($existing) {
        Unregister-ScheduledTask -TaskName $task -Confirm:$false
    }
    if ((Test-Path $exe) -and $existing) {
        & $exe hooks remove
        if ($LASTEXITCODE) { throw 'Hook removal failed' }
    }
    Update-BridgePath $true
    if (Test-Path $exe) { Remove-Item -LiteralPath $exe }
    if (Test-Path $installedScript) { Remove-Item -LiteralPath $installedScript }
    if (Test-Path $launcher) { Remove-Item -LiteralPath $launcher }
    if (Test-Path $service) { Remove-Item -LiteralPath $service }
    return
}
if ($Activate) {
    if (!(Test-Path -LiteralPath $config)) { throw 'Run codex-feishu-bridge setup first.' }
    if ($existing) {
        if ($existing.State -ne 'Running') { Start-ScheduledTask -InputObject $existing }
        return
    }
} else {
    New-Item -ItemType Directory -Force -Path $base | Out-Null
    $arch = if ([Runtime.InteropServices.RuntimeInformation]::OSArchitecture -eq 'Arm64') { 'arm64' } else { 'amd64' }
    # Caston: The NSIS installer stages the binary and launcher source next to this script.
    $root = $PSScriptRoot
    $launcherSource = Join-Path $root 'windows/Launcher.cs'
    if (-not (Test-Path -LiteralPath $launcherSource)) {
        $root = Split-Path -Parent $PSScriptRoot
        $launcherSource = Join-Path $root 'packaging/windows/Launcher.cs'
    }
    $source = Join-Path $root "dist/windows-$arch/codex-feishu-bridge.exe"
    if (-not (Test-Path $source)) {
        Push-Location $root
        try {
            & go build -trimpath -tags nethttpomithttp2 -ldflags '-s -w' -o $source .
            if ($LASTEXITCODE) { throw 'Build failed' }
        } finally { Pop-Location }
    }
    # Caston: Build a small windowless entry point before stopping the existing receiver.
    $compiler = Join-Path $env:SystemRoot 'Microsoft.NET/Framework/v4.0.30319/csc.exe'
    $temporary = Join-Path $base ("launcher-" + [guid]::NewGuid().ToString('N') + ".exe")
    try {
        & $compiler /nologo /target:winexe /platform:anycpu /optimize+ "/out:$temporary" $launcherSource
        if ($LASTEXITCODE) { throw 'Windowless launcher build failed' }
        Stop-BridgeTask
        Copy-Item -LiteralPath $source -Destination $exe -Force
        Move-Item -LiteralPath $temporary -Destination $launcher -Force
    } finally {
        if (Test-Path $temporary) { Remove-Item -LiteralPath $temporary }
    }
    Copy-Item -LiteralPath $PSCommandPath -Destination $installedScript -Force
    Update-BridgePath $false
    if (!(Test-Path -LiteralPath $config)) {
        if (!$DeferPairing) {
            & $exe setup
            if ($LASTEXITCODE) { throw 'Pairing failed. Retry codex-feishu-bridge setup.' }
        }
        return
    }
}
& $exe hooks install
if ($LASTEXITCODE) { throw 'Hook installation failed' }
$user = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
# Caston: The launcher waits for the receiver so the scheduled task tracks its lifetime.
$action = New-ScheduledTaskAction -Execute $launcher -WorkingDirectory $base
$settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 10 -RestartInterval (New-TimeSpan -Minutes 1) -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName $task -Action $action -Trigger $trigger -Settings $settings -User $user -RunLevel Limited -Force | Out-Null
Start-ScheduledTask -TaskName $task
Start-Sleep -Seconds 2
if ((Get-ScheduledTask -TaskName $task).State -ne 'Running') { throw 'Receiver failed to start. Check serve.log.' }
if (Test-Path $service) { Remove-Item -LiteralPath $service }
Write-Host 'Review the installed commands in Codex /hooks.'
