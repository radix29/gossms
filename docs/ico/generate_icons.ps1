# Generates goSSMS application-icon candidates for the Windows, macOS and Linux
# installers, and the shipping icon set for the chosen one.
#
#   powershell -NoProfile -File ico\generate_icons.ps1
#   powershell -NoProfile -File ico\generate_icons.ps1 -Iconset 03_breakout
#
# Output is written next to this script:
#   <design>_1024.png        master, 1024 x 1024, every candidate
#   <design>.ico             multi-size Windows icon, every candidate
#   contact_sheet.png        every candidate at hero and installer sizes
#
# Candidate numbers are stable across review rounds, so the sequence has gaps
# where concepts were cut. 03 and 07 survived review; 13 is 03 with a larger
# Terminal window, and 14 is 13 with the SSMS 21/22 mark.
#
# -Iconset names the design that gets the packaging set, and defaults to the
# current pick. That set lands in per-platform directories, each laid out so it
# can be copied straight into a package:
#   win/     gossms.ico, plus a 256 px PNG
#   mac/     gossms.iconset/, ready for: iconutil -c icns gossms.iconset
#   linux/   hicolor/<n>x<n>/apps/gossms.png
# All three are rebuilt from scratch on every run, so they never mix designs.
# Pass -Iconset '' to skip them and only refresh the candidates.
#
# Every design is a scriptblock parameterised on the canvas size, so each target
# size is rendered natively at that size instead of downsampled from the master.
# That is what makes the 16 px column of the contact sheet trustworthy.
#
# The set leans on two cues throughout: macOS Terminal (rounded window chrome and
# traffic lights) and SQL Server (the three-disc database cylinder). 14 swaps the
# cylinder for the SSMS 21/22 mark; ico/ssms.jpg is the reference for it and is a
# source input, not build output.

[CmdletBinding()]
param(
  [AllowEmptyString()]
  [string]$Iconset = '14_breakout_ssms'
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing

$OutDir = $PSScriptRoot

# No design draws text, so no brand font is loaded. Segoe UI is only used for the
# contact sheet's own labels, which are scaffolding rather than part of any icon.
$UI = New-Object System.Drawing.FontFamily('Segoe UI')

# --------------------------------------------------------------- helpers -----
function C([string]$hex) { [System.Drawing.ColorTranslator]::FromHtml($hex) }
function A([int]$alpha, [string]$hex) {
  $c = C $hex
  [System.Drawing.Color]::FromArgb($alpha, $c.R, $c.G, $c.B)
}
function Br($color) { New-Object System.Drawing.SolidBrush($color) }

function RoundPath([single]$x, [single]$y, [single]$w, [single]$h, [single]$r) {
  $p = New-Object System.Drawing.Drawing2D.GraphicsPath
  if ($r -le 0) { $p.AddRectangle((New-Object System.Drawing.RectangleF($x, $y, $w, $h))); return $p }
  $d = $r * 2
  if ($d -gt $w) { $d = $w }
  if ($d -gt $h) { $d = $h }
  $p.AddArc($x, $y, $d, $d, 180, 90)
  $p.AddArc($x + $w - $d, $y, $d, $d, 270, 90)
  $p.AddArc($x + $w - $d, $y + $h - $d, $d, $d, 0, 90)
  $p.AddArc($x, $y + $h - $d, $d, $d, 90, 90)
  $p.CloseFigure()
  return $p
}

function Card($g, [single]$x, [single]$y, [single]$w, [single]$h, [single]$r, $fill,
              $border = $null, [single]$bw = 1) {
  $p = RoundPath $x $y $w $h $r
  if ($fill) { $b = Br $fill; $g.FillPath($b, $p); $b.Dispose() }
  if ($border -and $bw -gt 0) {
    $pen = New-Object System.Drawing.Pen($border, $bw)
    $g.DrawPath($pen, $p)
    $pen.Dispose()
  }
  $p.Dispose()
}

function Gradient($g, [single]$x, [single]$y, [single]$w, [single]$h, $c1, $c2, [single]$angle) {
  $rect = New-Object System.Drawing.RectangleF($x, $y, $w, $h)
  $b = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, $c1, $c2, $angle)
  $g.FillRectangle($b, $rect)
  $b.Dispose()
}

# Layered translucent outlines approximate a gaussian drop shadow.
function Shadow($g, [single]$x, [single]$y, [single]$w, [single]$h, [single]$r,
                [int]$spread = 16, [int]$alpha = 13, [single]$dy = 7, [string]$hex = '#00050F') {
  if ($spread -lt 1) { $spread = 1 }
  for ($i = $spread; $i -ge 1; $i--) {
    $p = RoundPath ($x - $i) ($y - $i + $dy) ($w + 2 * $i) ($h + 2 * $i) ($r + $i)
    $b = Br (A $alpha $hex)
    $g.FillPath($b, $p)
    $b.Dispose(); $p.Dispose()
  }
}

# ------------------------------------------------------------ icon marks -----
# Squircle plate filling the canvas. macOS-ish 22.5% corner radius; Windows and
# Linux render the plate as-is.
function IconBg($g, [single]$S, $c1, $c2 = $null, [single]$angle = 60) {
  $p = RoundPath 0 0 $S $S ($S * 0.225)
  $st = $g.Save()
  $g.SetClip($p)
  if ($c2) { Gradient $g 0 0 $S $S $c1 $c2 $angle }
  else { $b = Br $c1; $g.FillRectangle($b, 0, 0, $S, $S); $b.Dispose() }
  $g.Restore($st); $p.Dispose()
}

# A `>_` shell prompt. $size is the chevron's height; the mark is centred on
# ($cx,$cy) as a whole, underscore included.
function PromptMark($g, [single]$cx, [single]$cy, [single]$size, $chevColor, $barColor) {
  $sw = $size * 0.20
  $half = $size / 2
  $adv = $size * 0.48
  $gap = $size * 0.20
  $barW = $size * 0.60
  $barH = $sw * 0.82
  $x0 = $cx - ($adv + $gap + $barW) / 2

  $pen = New-Object System.Drawing.Pen($chevColor, $sw)
  $pen.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
  $pen.EndCap = [System.Drawing.Drawing2D.LineCap]::Round
  $pen.LineJoin = [System.Drawing.Drawing2D.LineJoin]::Round
  $g.DrawLines($pen, @(
    (New-Object System.Drawing.PointF(($x0 + $sw / 2), ($cy - $half + $sw / 2))),
    (New-Object System.Drawing.PointF(($x0 + $adv - $sw / 2), $cy)),
    (New-Object System.Drawing.PointF(($x0 + $sw / 2), ($cy + $half - $sw / 2)))
  ))
  $pen.Dispose()

  Card $g ($x0 + $adv + $gap) ($cy + $half - $barH) $barW $barH ($barH / 2) $barColor
}

# Classic three-disc database cylinder. bandW 0 suppresses the divider arcs, for
# designs that overlay the barrel.
function DbCylinder($g, [single]$x, [single]$y, [single]$w, [single]$h,
                    $topColor, $c1, $c2, $bandColor = $null, [single]$bandW = 0) {
  $eh = $w * 0.32
  if ($eh -gt $h * 0.5) { $eh = $h * 0.5 }
  $barrelTop = $y + $eh / 2
  $barrelH = $h - $eh

  $rect = New-Object System.Drawing.RectangleF($x, $barrelTop, $w, $barrelH)
  $gb = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, $c1, $c2, 0)
  $g.FillRectangle($gb, $rect)
  $g.FillEllipse($gb, $x, ($y + $h - $eh), $w, $eh)
  $gb.Dispose()

  $tb = Br $topColor
  $g.FillEllipse($tb, $x, $y, $w, $eh)
  $tb.Dispose()

  if ($bandW -gt 0 -and $bandColor) {
    $pen = New-Object System.Drawing.Pen($bandColor, $bandW)
    $pen.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
    $pen.EndCap = [System.Drawing.Drawing2D.LineCap]::Round
    for ($i = 1; $i -le 2; $i++) {
      $by = $barrelTop + $barrelH * ($i / 3.0)
      $g.DrawArc($pen, $x, ($by - $eh / 2), $w, $eh, 0, 180)
    }
    $pen.Dispose()
  }
}

# One ribbon of the SSMS 21/22 mark, traced on the same cylinder surface that
# DbCylinder implies, so the two marks are interchangeable in a layout.
#
# The front half of the cylinder is parameterised by f, where f=0 is the right
# edge and f=1 the left; u is the height fraction between the two rim centres.
# A ribbon is the band u = (1-f) +/- bandW/2 (or u = f, mirrored), which is what
# makes it wrap the surface instead of reading as a flat diagonal: every point
# carries the same (eh/2)*sin(theta) bulge as the rim ellipses.
#
# Clamping u to [0,1] flattens each end onto a rim ellipse's front arc exactly,
# so the rims drawn afterwards cover the joins.
function SsmsRibbonPath([single]$cx, [single]$yTop, [single]$rw, [single]$eh, [single]$span,
                        [single]$bandW, [int]$dir, [int]$steps = 56) {
  $edgeA = New-Object System.Drawing.PointF[] ($steps + 1)
  $edgeB = New-Object System.Drawing.PointF[] ($steps + 1)
  for ($i = 0; $i -le $steps; $i++) {
    $f = $i / [single]$steps
    $th = [Math]::PI * $f
    $px = $cx + $rw * [Math]::Cos($th)
    $bulge = ($eh / 2) * [Math]::Sin($th)
    $u = if ($dir -ge 0) { 1 - $f } else { $f }

    $u1 = $u - $bandW / 2; if ($u1 -lt 0) { $u1 = 0 } elseif ($u1 -gt 1) { $u1 = 1 }
    $u2 = $u + $bandW / 2; if ($u2 -lt 0) { $u2 = 0 } elseif ($u2 -gt 1) { $u2 = 1 }

    $edgeA[$i] = New-Object System.Drawing.PointF($px, ($yTop + $span * $u1 + $bulge))
    $edgeB[$steps - $i] = New-Object System.Drawing.PointF($px, ($yTop + $span * $u2 + $bulge))
  }
  $p = New-Object System.Drawing.Drawing2D.GraphicsPath
  $p.AddPolygon(($edgeA + $edgeB))
  return $p
}

# The SSMS 21/22 database mark: two rim rings with two ribbons crossing between
# them. Same bounding box contract as DbCylinder, so it drops into a layout built
# for the cylinder — including 03's and 13's oversized-silhouette keyline.
#
# One gradient brush covers the whole mark, which is what keeps the rims and
# ribbons reading as a single object. Because that makes the crossing invisible
# where the two ribbons share a colour, the back ribbon is shaded down: that
# shading is the only depth cue at the centre, so do not drop it.
function SsmsMark($g, [single]$x, [single]$y, [single]$w, [single]$h,
                  $cDeep, $cMid, $cPale,
                  [single]$bandW = 0.34, [single]$ringInner = 0.62) {
  $eh = $w * 0.33
  if ($eh -gt $h * 0.46) { $eh = $h * 0.46 }
  $cx = $x + $w / 2
  $rw = $w / 2
  $yTop = $y + $eh / 2
  $span = $h - $eh

  $rect = New-Object System.Drawing.RectangleF($x, $y, $w, $h)
  $gb = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, $cDeep, $cPale, [single]14)
  $cb = New-Object System.Drawing.Drawing2D.ColorBlend(3)
  $cb.Positions = [single[]]@(0.0, 0.45, 1.0)
  $cb.Colors = @($cDeep, $cMid, $cPale)
  $gb.InterpolationColors = $cb

  # back ribbon: top-left down to bottom-right
  $back = SsmsRibbonPath $cx $yTop $rw $eh $span $bandW 1
  $g.FillPath($gb, $back)
  $sb = Br (A 58 '#05122A'); $g.FillPath($sb, $back); $sb.Dispose()
  $back.Dispose()

  # front ribbon: top-right down to bottom-left
  $front = SsmsRibbonPath $cx $yTop $rw $eh $span $bandW -1
  $g.FillPath($gb, $front)
  $front.Dispose()

  # rims last, bottom then top, each a ring so the mark stays open like the
  # reference. Drawn over the ribbons, which hides their clamped ends.
  foreach ($ry in @(($y + $h - $eh), $y)) {
    $iw = $w * $ringInner
    $ih = $eh * $ringInner
    $p = New-Object System.Drawing.Drawing2D.GraphicsPath
    $p.AddEllipse($x, $ry, $w, $eh)
    $p.AddEllipse(($x + ($w - $iw) / 2), ($ry + ($eh - $ih) / 2), $iw, $ih)
    $g.FillPath($gb, $p)
    $p.Dispose()
  }
  $gb.Dispose()
}

# macOS close/minimise/zoom dots. $x is the centre of the first dot.
function TrafficLights($g, [single]$x, [single]$cy, [single]$r, [single]$pitch) {
  $cols = @('#FF5F57', '#FEBC2E', '#28C840')
  for ($i = 0; $i -lt 3; $i++) {
    $b = Br (C $cols[$i])
    $g.FillEllipse($b, ($x + $i * $pitch - $r), ($cy - $r), ($r * 2), ($r * 2))
    $b.Dispose()
  }
}

# Rounded window with a title strip. The strip is clipped to the window path so
# its top corners follow the window radius.
function WindowFrame($g, [single]$x, [single]$y, [single]$w, [single]$h, [single]$r,
                     $body, $title = $null, [single]$titleH = 0,
                     $border = $null, [single]$bw = 0,
                     [int]$shadowSpread = 0, [single]$shadowDy = 0) {
  if ($shadowSpread -ge 1) { Shadow $g $x $y $w $h $r $shadowSpread 16 $shadowDy }
  Card $g $x $y $w $h $r $body
  if ($title -and $titleH -gt 0) {
    $p = RoundPath $x $y $w $h $r
    $st = $g.Save(); $g.SetClip($p)
    $b = Br $title
    $g.FillRectangle($b, $x, $y, $w, $titleH)
    $b.Dispose()
    $g.Restore($st); $p.Dispose()
  }
  if ($border -and $bw -gt 0) { Card $g $x $y $w $h $r $null $border $bw }
}

# ---------------------------------------------------------------- palette ----
$WHITE = C '#FFFFFF'
$NAVY1 = C '#16314F'
$NAVY2 = C '#091422'
$SCREEN = C '#0C1B2E'
$TITLE = C '#1D3A5C'
$BLUE_L = C '#2E86E8'
$BLUE_D = C '#0B4FA8'
$BLUE_T = C '#4D9BF0'
$MINT = C '#3FD37A'

# SSMS 21/22 mark, sampled from ico/ssms.jpg: deep indigo-blue on the left,
# azure through the middle, pale lavender at the right.
$SSMS_D = C '#1A3FB8'
$SSMS_M = C '#1E90F6'
$SSMS_P = C '#C9D3F7'

# ---------------------------------------------------------------- designs ----
$Designs = @(
  @{
    Id    = '03'
    Name  = '03_breakout'
    Label = 'Breakout'
    Note  = 'Window with the database breaking out. Most depth.'
    Render = {
      param($g, [single]$S)
      IconBg $g $S $BLUE_L $BLUE_D 60

      $wx = $S * 0.095; $wy = $S * 0.155; $ww = $S * 0.620; $wh = $S * 0.500
      $wr = $S * 0.085; $th = $S * 0.105
      WindowFrame $g $wx $wy $ww $wh $wr $SCREEN $TITLE $th (A 205 '#FFFFFF') ($S * 0.012) `
        ([int][Math]::Max(1, $S * 0.020)) ($S * 0.010)
      TrafficLights $g ($wx + $S * 0.048) ($wy + $th / 2) ($S * 0.021) ($S * 0.060)
      # prompt sits left of centre so the cylinder cannot cover the underscore
      PromptMark $g ($wx + $ww * 0.36) ($S * 0.463) ($S * 0.135) $WHITE $MINT

      # cylinder overlapping the window's lower-right corner. It gets a white
      # keyline matching the window's stroke rather than a drop shadow: Shadow
      # traces rounded rectangles, which leaves a visible square halo around a
      # cylinder on a flat plate. Opaque, because the translucent white would
      # compound where the barrel and end caps overlap.
      $o = $S * 0.014
      DbCylinder $g ($S * 0.485 - $o) ($S * 0.425 - $o) ($S * 0.415 + 2 * $o) ($S * 0.440 + 2 * $o) `
        (C '#F0F6FD') (C '#F0F6FD') (C '#F0F6FD')
      DbCylinder $g ($S * 0.485) ($S * 0.425) ($S * 0.415) ($S * 0.440) `
        $BLUE_T $BLUE_L $BLUE_D (A 150 '#BFDCFF') ($S * 0.014)
    }
  },
  @{
    # A full-bleed window: the plate itself is the Terminal. The traffic lights
    # stay top-left, because macOS window controls always do.
    Id    = '07'
    Name  = '07_fullbleed_swap'
    Label = 'Full-bleed, swapped'
    Note  = 'Same window, order reversed. Prompt leads, database follows.'
    Render = {
      param($g, [single]$S)
      IconBg $g $S $NAVY1 $NAVY2 55

      $plate = RoundPath 0 0 $S $S ($S * 0.225)
      $st = $g.Save(); $g.SetClip($plate)
      $b = Br $TITLE
      $g.FillRectangle($b, 0, 0, $S, ($S * 0.205)); $b.Dispose()
      $g.Restore($st); $plate.Dispose()

      TrafficLights $g ($S * 0.095) ($S * 0.1025) ($S * 0.032) ($S * 0.095)

      PromptMark $g ($S * 0.295) ($S * 0.545) ($S * 0.235) $WHITE $MINT
      DbCylinder $g ($S * 0.570) ($S * 0.345) ($S * 0.335) ($S * 0.400) `
        $BLUE_T $BLUE_L $BLUE_D (A 150 '#BFDCFF') ($S * 0.013)
    }
  },
  @{
    # 03 with the window grown and the title strip deepened, so the chrome reads
    # as a macOS Terminal rather than a generic window. The cylinder shrinks a
    # little to pay for it and still breaks out of the lower-right corner.
    Id    = '13'
    Name  = '13_breakout_terminal'
    Label = 'Breakout, larger Terminal'
    Note  = '03 with a bigger window and an unmistakable title bar.'
    Render = {
      param($g, [single]$S)
      IconBg $g $S $BLUE_L $BLUE_D 60

      # title strip is a quarter of the window height, which is what lets the
      # traffic lights survive as three distinct dots down to 32 px
      $wx = $S * 0.080; $wy = $S * 0.120; $ww = $S * 0.720; $wh = $S * 0.580
      $wr = $S * 0.090; $th = $S * 0.145
      WindowFrame $g $wx $wy $ww $wh $wr $SCREEN $TITLE $th (A 205 '#FFFFFF') ($S * 0.013) `
        ([int][Math]::Max(1, $S * 0.020)) ($S * 0.010)
      TrafficLights $g ($wx + $S * 0.060) ($wy + $th / 2) ($S * 0.027) ($S * 0.076)
      # prompt sits left of centre so the cylinder cannot cover the underscore
      PromptMark $g ($wx + $ww * 0.330) ($S * 0.490) ($S * 0.150) $WHITE $MINT

      # oversized copy is a keyline, for the reason given in 03
      $o = $S * 0.014
      DbCylinder $g ($S * 0.530 - $o) ($S * 0.470 - $o) ($S * 0.385 + 2 * $o) ($S * 0.420 + 2 * $o) `
        (C '#F0F6FD') (C '#F0F6FD') (C '#F0F6FD')
      DbCylinder $g ($S * 0.530) ($S * 0.470) ($S * 0.385) ($S * 0.420) `
        $BLUE_T $BLUE_L $BLUE_D (A 150 '#BFDCFF') ($S * 0.014)
    }
  },
  @{
    # 13 with the three-disc cylinder swapped for the SSMS 21/22 mark. The mark
    # is open, so the oversized silhouette behind it is a solid pale shape rather
    # than only a keyline: it backs the ring holes and the gaps beside the
    # crossing, which is what keeps a blue mark legible on a blue plate.
    Id    = '14'
    Name  = '14_breakout_ssms'
    Label = 'Breakout, SSMS mark'
    Note  = '13 with the SSMS 21/22 mark in place of the cylinder.'
    Render = {
      param($g, [single]$S)
      IconBg $g $S $BLUE_L $BLUE_D 60

      $wx = $S * 0.080; $wy = $S * 0.120; $ww = $S * 0.720; $wh = $S * 0.580
      $wr = $S * 0.090; $th = $S * 0.145
      WindowFrame $g $wx $wy $ww $wh $wr $SCREEN $TITLE $th (A 205 '#FFFFFF') ($S * 0.013) `
        ([int][Math]::Max(1, $S * 0.020)) ($S * 0.010)
      TrafficLights $g ($wx + $S * 0.060) ($wy + $th / 2) ($S * 0.027) ($S * 0.076)
      PromptMark $g ($wx + $ww * 0.330) ($S * 0.490) ($S * 0.150) $WHITE $MINT

      # DbCylinder draws the silhouette the SSMS mark occupies, so it still makes
      # the backing plate; bandW 0 keeps its divider arcs out of it.
      $o = $S * 0.014
      DbCylinder $g ($S * 0.530 - $o) ($S * 0.470 - $o) ($S * 0.385 + 2 * $o) ($S * 0.420 + 2 * $o) `
        (C '#F0F6FD') (C '#F0F6FD') (C '#F0F6FD')
      SsmsMark $g ($S * 0.530) ($S * 0.470) ($S * 0.385) ($S * 0.420) `
        $SSMS_D $SSMS_M $SSMS_P 0.44
    }
  }
)

# ------------------------------------------------------------------ render ---
function NewCanvas([int]$S) {
  $bmp = New-Object System.Drawing.Bitmap($S, $S, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
  $g = [System.Drawing.Graphics]::FromImage($bmp)
  $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
  $g.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::AntiAliasGridFit
  $g.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
  $g.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
  $g.CompositingQuality = [System.Drawing.Drawing2D.CompositingQuality]::HighQuality
  return , @($bmp, $g)
}

function RenderAt($design, [int]$S) {
  $r = NewCanvas $S
  $bmp = $r[0]; $g = $r[1]
  & $design.Render $g ([single]$S) | Out-Null
  $g.Dispose()
  return $bmp
}

# Paste a pre-rendered icon at 1:1 on integer pixels. The integer Rectangle
# overload is deliberate: PowerShell mis-resolves DrawImage's float overload,
# and fractional placement would resample the small icons, which defeats the
# point of rendering each size natively.
function Blit($g, $img, $x, $y, [int]$size) {
  $rect = New-Object System.Drawing.Rectangle([int][Math]::Round($x), [int][Math]::Round($y), $size, $size)
  $g.DrawImage([System.Drawing.Image]$img, $rect)
}

# Windows .ico container. Vista and later accept PNG-compressed frames at every
# size, which keeps the file small and the 256 px frame sharp.
function WriteIco($design, [string]$path, [int[]]$sizes) {
  $frames = @()
  foreach ($s in $sizes) {
    $bmp = RenderAt $design $s
    $ms = New-Object System.IO.MemoryStream
    $bmp.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png)
    $frames += , @{ Size = $s; Bytes = $ms.ToArray() }
    $ms.Dispose(); $bmp.Dispose()
  }

  $fs = [System.IO.File]::Create($path)
  $bw = New-Object System.IO.BinaryWriter($fs)
  $bw.Write([uint16]0)               # reserved
  $bw.Write([uint16]1)               # type: icon
  $bw.Write([uint16]$frames.Count)
  $offset = 6 + 16 * $frames.Count
  foreach ($f in $frames) {
    $dim = if ($f.Size -ge 256) { 0 } else { $f.Size }   # 0 means 256
    $bw.Write([byte]$dim)            # width
    $bw.Write([byte]$dim)            # height
    $bw.Write([byte]0)               # palette entries
    $bw.Write([byte]0)               # reserved
    $bw.Write([uint16]1)             # colour planes
    $bw.Write([uint16]32)            # bits per pixel
    $bw.Write([uint32]$f.Bytes.Length)
    $bw.Write([uint32]$offset)
    $offset += $f.Bytes.Length
  }
  foreach ($f in $frames) { $bw.Write($f.Bytes) }
  $bw.Dispose(); $fs.Dispose()
}

$IcoSizes = @(16, 24, 32, 48, 64, 128, 256)

foreach ($d in $Designs) {
  $master = RenderAt $d 1024
  $mp = Join-Path $OutDir ("{0}_1024.png" -f $d.Name)
  $master.Save($mp, [System.Drawing.Imaging.ImageFormat]::Png)
  $master.Dispose()

  WriteIco $d (Join-Path $OutDir ("{0}.ico" -f $d.Name)) $IcoSizes
  Write-Host ("wrote {0}_1024.png + {0}.ico" -f $d.Name)
}

# ----------------------------------------------------------- contact sheet ---
# Hero at 192 px, then the sizes installers and shells actually use, on light
# and on dark, so a candidate that dissolves in a taskbar is obvious here.
$Strip = @(64, 48, 32, 16)
$HERO = 192
$CellW = 400; $CellH = 356
$Cols = [int][Math]::Min(3, $Designs.Count)
$Rows = [int][Math]::Ceiling($Designs.Count / [double]$Cols)
$M = 30; $Gut = 22; $TitleH = 88

$SW = $M * 2 + $Cols * $CellW + ($Cols - 1) * $Gut
$SH = $TitleH + $M + $Rows * $CellH + ($Rows - 1) * $Gut + $M

$sheet = New-Object System.Drawing.Bitmap($SW, $SH, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
$sg = [System.Drawing.Graphics]::FromImage($sheet)
$sg.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
$sg.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::ClearTypeGridFit
$sg.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
$sg.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality

$bgb = Br (C '#F2F5F9')
$sg.FillRectangle($bgb, 0, 0, $SW, $SH); $bgb.Dispose()

$fT = New-Object System.Drawing.Font($UI, 24, [System.Drawing.FontStyle]::Bold)
$fS = New-Object System.Drawing.Font($UI, 11, [System.Drawing.FontStyle]::Regular)
$fL = New-Object System.Drawing.Font($UI, 14, [System.Drawing.FontStyle]::Bold)
$fN = New-Object System.Drawing.Font($UI, 10.5, [System.Drawing.FontStyle]::Regular)
$fP = New-Object System.Drawing.Font($UI, 9, [System.Drawing.FontStyle]::Regular)

$bInk = Br (C '#0B2038')
$bDim = Br (C '#5D7893')
$bTiny = Br (C '#8DA4BC')
$bWhiteDim = Br (C '#93A6BA')

$sg.DrawString('goSSMS application icon candidates', $fT, $bInk, 30, 20)
$sg.DrawString('macOS Terminal plus SQL Server. One design ships on all three platforms. Each size is rendered natively.',
  $fS, $bDim, 32, 64)

for ($i = 0; $i -lt $Designs.Count; $i++) {
  $d = $Designs[$i]
  $cx = $M + ($i % $Cols) * ($CellW + $Gut)
  $cy = $TitleH + $M + [Math]::Floor($i / $Cols) * ($CellH + $Gut)

  Card $sg $cx $cy $CellW $CellH 14 (C '#FFFFFF') (C '#DEE6EF') 1
  $pad = 18

  $sg.DrawString(("{0}  {1}" -f $d.Id, $d.Label), $fL, $bInk, ($cx + $pad), ($cy + 12))

  # hero
  $heroBmp = RenderAt $d $HERO
  Blit $sg $heroBmp ($cx + $pad) ($cy + 40) $HERO
  $heroBmp.Dispose()

  # light strip, to the right of the hero. The gap is tuned so the four rows
  # total no more than the hero height; any larger and the 16 px row disappears
  # behind the dark strip below.
  $sx = $cx + $pad + $HERO + 22
  $sy = $cy + 42
  foreach ($s in $Strip) {
    $b = RenderAt $d $s
    Blit $sg $b $sx $sy $s
    $b.Dispose()
    $sg.DrawString(("{0}px" -f $s), $fP, $bTiny, ($sx + 72), ($sy + [Math]::Max(0, $s / 2 - 8)))
    $sy += $s + 8
  }

  # dark strip, for taskbar and dock backgrounds
  $dy = $cy + 40 + $HERO + 14
  Card $sg ($cx + $pad) $dy ($CellW - 2 * $pad) 62 10 (C '#1B2026')
  $dx = $cx + $pad + 16
  foreach ($s in $Strip) {
    $b = RenderAt $d $s
    Blit $sg $b $dx ($dy + (62 - $s) / 2) $s
    $b.Dispose()
    $dx += $s + 18
  }
  $sg.DrawString('on dark', $fP, $bWhiteDim, ($cx + $CellW - $pad - 52), ($dy + 24))

  $sg.DrawString($d.Note, $fN, $bDim, ($cx + $pad), ($dy + 72))
}

$bInk.Dispose(); $bDim.Dispose(); $bTiny.Dispose(); $bWhiteDim.Dispose()
$fT.Dispose(); $fS.Dispose(); $fL.Dispose(); $fN.Dispose(); $fP.Dispose()

$sp = Join-Path $OutDir 'contact_sheet.png'
$sheet.Save($sp, [System.Drawing.Imaging.ImageFormat]::Png)
$sg.Dispose(); $sheet.Dispose()
Write-Host 'wrote contact_sheet.png'

# -------------------------------------------------------- packaging icon set ---
# The platform directories are rebuilt from scratch each run: a stale file from a
# previously chosen design would otherwise sit in a package directory looking
# current. To make that safe, a directory is only ever deleted if it carries the
# marker this script wrote - anything else is left alone and raises instead, so a
# hand-made ico/win can never be destroyed by a regeneration.
$MarkerName = '.generated'
$MarkerText = 'Written by ico/generate_icons.ps1. This directory is rebuilt on every run; safe to delete.'

function EnsureDir([string]$path) {
  New-Item -ItemType Directory -Force -Path $path | Out-Null
  return $path
}

function FreshDir([string]$path) {
  $marker = Join-Path $path $MarkerName
  if (Test-Path $path) {
    if (-not (Test-Path $marker)) {
      throw "'$path' exists but was not generated by this script (no $MarkerName marker). Move or delete it by hand first."
    }
    Remove-Item -Recurse -Force $path
  }
  New-Item -ItemType Directory -Force -Path $path | Out-Null
  Set-Content -Path $marker -Value $MarkerText -Encoding ascii
  return $path
}

if ($Iconset) {
  $d = $Designs | Where-Object { $_.Name -eq $Iconset -or $_.Name -like "*$Iconset*" } | Select-Object -First 1
  if (-not $d) { throw "no design matches '$Iconset'. Known: $(($Designs | ForEach-Object Name) -join ', ')" }

  # Packages want the binary's name, not the design's, so everything below is
  # emitted as `gossms`. The design that produced it is recorded in ico/README.md.
  $App = 'gossms'

  # --- Windows ---------------------------------------------------------------
  # The .ico is what goes into the goversioninfo/rsrc .syso, and what an Inno or
  # NSIS installer points SetupIconFile at. winget itself carries no icon: the
  # manifest has no icon field, so the Store/UI icon is read out of the installed
  # binary. Getting it into the .syso is therefore the whole job.
  $winDir = FreshDir (Join-Path $OutDir 'win')
  WriteIco $d (Join-Path $winDir ("{0}.ico" -f $App)) $IcoSizes
  $b = RenderAt $d 256
  $b.Save((Join-Path $winDir ("{0}-256.png" -f $App)), [System.Drawing.Imaging.ImageFormat]::Png)
  $b.Dispose()
  Write-Host ("wrote win/{0}.ico ({1} frames) + win/{0}-256.png" -f $App, $IcoSizes.Count)

  # --- macOS -----------------------------------------------------------------
  # iconutil only runs on macOS, so this stops at the .iconset; convert there:
  #   iconutil -c icns gossms.iconset
  # The .icns belongs in Contents/Resources of the .app bundle, named by
  # CFBundleIconFile. A Homebrew formula shipping a bare binary has nowhere to put
  # an icon at all - it only matters for a cask or a bundled .app.
  $macDir = FreshDir (Join-Path $OutDir 'mac')
  $macSet = EnsureDir (Join-Path $macDir ("{0}.iconset" -f $App))
  $mac = @(
    @{ N = 'icon_16x16.png'; S = 16 },      @{ N = 'icon_16x16@2x.png'; S = 32 },
    @{ N = 'icon_32x32.png'; S = 32 },      @{ N = 'icon_32x32@2x.png'; S = 64 },
    @{ N = 'icon_128x128.png'; S = 128 },   @{ N = 'icon_128x128@2x.png'; S = 256 },
    @{ N = 'icon_256x256.png'; S = 256 },   @{ N = 'icon_256x256@2x.png'; S = 512 },
    @{ N = 'icon_512x512.png'; S = 512 },   @{ N = 'icon_512x512@2x.png'; S = 1024 }
  )
  foreach ($m in $mac) {
    $b = RenderAt $d $m.S
    $b.Save((Join-Path $macSet $m.N), [System.Drawing.Imaging.ImageFormat]::Png)
    $b.Dispose()
  }
  Write-Host ("wrote mac/{0}.iconset ({1} PNGs)" -f $App, $mac.Count)

  # --- Linux -----------------------------------------------------------------
  # Copy linux/hicolor over /usr/share/icons/hicolor in the .deb. The icon name
  # must match the Icon= key of the .desktop entry, which this script does not
  # generate - without that entry the theme tree is never consulted.
  $lnxDir = FreshDir (Join-Path $OutDir 'linux')
  $hicolor = Join-Path $lnxDir 'hicolor'
  foreach ($s in @(16, 22, 24, 32, 48, 64, 128, 256, 512)) {
    $apps = EnsureDir (Join-Path $hicolor ("{0}x{0}/apps" -f $s))
    $b = RenderAt $d $s
    $b.Save((Join-Path $apps ("{0}.png" -f $App)), [System.Drawing.Imaging.ImageFormat]::Png)
    $b.Dispose()
  }
  Write-Host ("wrote linux/hicolor (9 sizes, 16-512)")

  Write-Host ("packaging set built from {0}" -f $d.Name)
}

Write-Host 'done'
