# Generate a multi-resolution ICO for the SNMP Desk Windows executable.
# Draws the icon with GDI+ to match frontend/public/snmpdesk-icon.svg,
# with no dependency on ImageMagick or other external tools.
param(
  [string]$OutFile = (Join-Path $PSScriptRoot 'icon.ico')
)

Add-Type -AssemblyName System.Drawing

function New-IconBitmap([int]$size) {
  $bmp = New-Object System.Drawing.Bitmap($size, $size)
  $g = [System.Drawing.Graphics]::FromImage($bmp)
  $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
  $g.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic

  $scale = $size / 64.0
  $rect = New-Object System.Drawing.RectangleF(($scale * 2), ($scale * 2), ($scale * 60), ($scale * 60))
  $radius = $scale * 18

  $path = New-Object System.Drawing.Drawing2D.GraphicsPath
  $d = $radius * 2
  $path.AddArc($rect.X, $rect.Y, $d, $d, 180, 90)
  $path.AddArc($rect.Right - $d, $rect.Y, $d, $d, 270, 90)
  $path.AddArc($rect.Right - $d, $rect.Bottom - $d, $d, $d, 0, 90)
  $path.AddArc($rect.X, $rect.Bottom - $d, $d, $d, 90, 90)
  $path.CloseFigure()

  $bgBrush = New-Object System.Drawing.Drawing2D.LinearGradientBrush(
    $rect,
    [System.Drawing.Color]::FromArgb(255, 0x58, 0x7B, 0xFF),
    [System.Drawing.Color]::FromArgb(255, 0x31, 0x55, 0xD9),
    45.0)
  $g.FillPath($bgBrush, $path)
  $bgBrush.Dispose()

  $pen = New-Object System.Drawing.Pen([System.Drawing.Color]::FromArgb(230, 0xEA, 0xF0, 0xFF), ($scale * 3.2))
  $pen.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
  $pen.EndCap = [System.Drawing.Drawing2D.LineCap]::Round

  function Pt([double]$x, [double]$y) {
    return New-Object System.Drawing.PointF(($scale * $x), ($scale * $y))
  }

  $g.DrawLine($pen, (Pt 22 23.5), (Pt 31.5 31))
  $g.DrawLine($pen, (Pt 42 21), (Pt 34 30))
  $g.DrawLine($pen, (Pt 42 43), (Pt 34 35))
  $g.DrawLine($pen, (Pt 22 42), (Pt 31 35))
  $pen.Dispose()

  $white = [System.Drawing.Brushes]::White
  function Circle([double]$cx, [double]$cy, [double]$r) {
    $d2 = $scale * $r * 2
    $g.FillEllipse($white, (($scale * $cx) - ($scale * $r)), (($scale * $cy) - ($scale * $r)), $d2, $d2)
  }
  Circle 19.5 21.5 5.5
  Circle 44 18.5 5.5
  Circle 45 45 5.5
  Circle 19.5 44 5.5

  $signalRect = New-Object System.Drawing.RectangleF(($scale * 23), ($scale * 23), ($scale * 18), ($scale * 18))
  $signalBrush = New-Object System.Drawing.Drawing2D.LinearGradientBrush(
    $signalRect,
    [System.Drawing.Color]::FromArgb(255, 0xB8, 0xFF, 0xF0),
    [System.Drawing.Color]::FromArgb(255, 0x6D, 0xE0, 0xC4),
    45.0)
  $g.FillEllipse($signalBrush, $signalRect)
  $signalBrush.Dispose()

  $dark = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 0x17, 0x30, 0x5E))
  $inner = $scale * 6.4
  $g.FillEllipse($dark, (($scale * 32) - ($scale * 3.2)), (($scale * 32) - ($scale * 3.2)), $inner, $inner)
  $dark.Dispose()

  $g.Dispose()
  $path.Dispose()
  return $bmp
}

$sizes = @(16, 24, 32, 48, 64, 128, 256)

$streams = New-Object System.Collections.Generic.List[object]
foreach ($size in $sizes) {
  $bmp = New-IconBitmap $size
  $ms = New-Object System.IO.MemoryStream
  $bmp.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png)
  $streams.Add($ms)
  $bmp.Dispose()
}

# Assemble the ICO file (modern ICO allows PNG data directly in entries).
$fs = [System.IO.File]::Create($OutFile)
$bw = New-Object System.IO.BinaryWriter($fs)

# ICONDIR
$bw.Write([uint16]0)          # reserved
$bw.Write([uint16]1)          # type = icon
$bw.Write([uint16]$sizes.Count)

# Directory entries
$offset = 6 + (16 * $sizes.Count)
for ($i = 0; $i -lt $sizes.Count; $i++) {
  $size = $sizes[$i]
  $data = $streams[$i].ToArray()
  $dim = if ($size -ge 256) { 0 } else { $size }
  $bw.Write([byte]$dim)       # width
  $bw.Write([byte]$dim)       # height
  $bw.Write([byte]0)          # color count
  $bw.Write([byte]0)          # reserved
  $bw.Write([uint16]1)        # planes
  $bw.Write([uint16]32)       # bit count
  $bw.Write([uint32]$data.Length)
  $bw.Write([uint32]$offset)
  $offset += $data.Length
}

foreach ($ms in $streams) {
  $bw.Write($ms.ToArray())
  $ms.Dispose()
}

$bw.Dispose()
$fs.Dispose()

Write-Output ("Generated {0} with {1} sizes: {2}" -f $OutFile, $sizes.Count, ($sizes -join ', '))
