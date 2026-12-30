# Runs the built app on Windows and uses the right-click menu on two files.
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force ../out | Out-Null
Copy-Item build/bin/Wifihole.exe ../out/Wifihole-windows.exe
Start-Process build/bin/Wifihole.exe; Start-Sleep 15
Get-ItemProperty 'HKCU:\Software\Classes\Directory\shell\Wifihole\command'
$d = New-Item -ItemType Directory "$env:TEMP\right click"
'one' | Set-Content "$d\first file.txt"; 'two' | Set-Content "$d\second.txt"
Start-Process "$d\first file.txt" -Verb Wifihole
Start-Process "$d\second.txt" -Verb Wifihole
Start-Sleep 6
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds; $m = New-Object System.Drawing.Bitmap $b.Width, $b.Height
[System.Drawing.Graphics]::FromImage($m).CopyFromScreen(0, 0, 0, 0, $m.Size); $m.Save("$PWD/../out/screen-windows.png")
$n = @(Get-Process Wifihole).Count
"Running copies: $n"; if ($n -ne 1) { throw 'The right-click menu started a second copy' }
Get-NetUDPEndpoint -LocalPort 47810
