# Stop the probe build only. Never touches an installed pshell.exe or any other process.
Get-Process pshell-trace -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Milliseconds 500
"stopped: " + -not (Get-Process pshell-trace -ErrorAction SilentlyContinue)
