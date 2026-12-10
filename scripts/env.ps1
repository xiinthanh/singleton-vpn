# Loads .env into the current PowerShell session. The API reads only environment
# variables; Docker Compose and systemd load the same file themselves (Step 7).
# Usage, from the repo root:  . ./scripts/env.ps1
Get-Content .env | ForEach-Object {
    if ($_ -match '^([A-Z_]+)=(.*)$') {
        $name = $Matches[1]
        # Expand ${OTHER} from variables set by earlier lines.
        $value = [regex]::Replace($Matches[2], '\$\{([A-Z_]+)\}', {
                param($m) [Environment]::GetEnvironmentVariable($m.Groups[1].Value)
            })
        Set-Item "env:$name" $value
    }
}
