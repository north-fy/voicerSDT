# Run from a fresh PowerShell process. Only pass known settings to Voicer.
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$start = [Diagnostics.ProcessStartInfo]::new((Resolve-Path (Join-Path $root 'bin/Voicer.exe')).Path)
$start.UseShellExecute = $false
$start.WorkingDirectory = $root
$cfg = @{}
foreach ($line in Get-Content -LiteralPath (Join-Path $root '.env.local') -Encoding UTF8) {
    if ($line -match '^(OPENAI_API_KEY|AITUNNEL_STT_API_KEY|VOICER_STT_PROVIDER|VOICER_LLM_PROVIDER|VOICER_LLM_BASE_URL|VOICER_LLM_MODEL)=(.+)$') {
        $cfg[$Matches[1]] = $Matches[2].Trim()
    }
}
if ($cfg.VOICER_STT_PROVIDER -ne 'aitunnel' -or $cfg.AITUNNEL_STT_API_KEY -notlike 'sk-aitunnel-*' -or
    $cfg.VOICER_LLM_PROVIDER -ne 'openai' -or $cfg.OPENAI_API_KEY -notlike 'sk-aitunnel-*' -or
    $cfg.VOICER_LLM_BASE_URL -cne 'https://api.aitunnel.ru/v1' -or !$cfg.VOICER_LLM_MODEL) {
    throw 'Check AITunnel settings in .env.local'
}
foreach ($name in $cfg.Keys) { $start.EnvironmentVariables[$name] = $cfg[$name] }
$start.EnvironmentVariables['VOICER_KEYCHAIN_DISABLED'] = '1'
$start.EnvironmentVariables['VOICER_AUTOSTART_LISTEN'] = '0'
$start.EnvironmentVariables['VOICER_AUTOSTART_ASK'] = ''
$start.EnvironmentVariables['VOICER_STT_LANGUAGE'] = 'ru'
$start.EnvironmentVariables['VOICER_STT_MODEL'] = 'nova-3'
$null = [Diagnostics.Process]::Start($start)
