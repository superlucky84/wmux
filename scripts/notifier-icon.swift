// Draws the wmux notifier app icon (notifier/AppIcon.icns) in the TUI palette (internal/tui/render.go):
// a tmux-like split window whose active pane glows, with a notice dot on its corner.
//
//   swift scripts/notifier-icon.swift icon.png             (1024 x 1024)
//   mkdir AppIcon.iconset; for s in 16 32 128 256 512; do
//     sips -z $s $s icon.png --out AppIcon.iconset/icon_${s}x${s}.png
//     sips -z $((s*2)) $((s*2)) icon.png --out AppIcon.iconset/icon_${s}x${s}@2x.png; done
//   iconutil -c icns AppIcon.iconset -o notifier/AppIcon.icns
import AppKit

let size: CGFloat = 1024
func rgb(_ hex: UInt32, _ alpha: CGFloat = 1) -> NSColor {
    NSColor(srgbRed: CGFloat((hex >> 16) & 0xFF) / 255, green: CGFloat((hex >> 8) & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255, alpha: alpha)
}
let accent = rgb(0x8B8DFF), cyan = rgb(0x79D4FF), green = rgb(0x7AD9A8)

// strokeGradient strokes a path with a gradient (round caps and joins).
func strokeGradient(_ path: NSBezierPath, width: CGFloat, _ gradient: NSGradient, angle: CGFloat) {
    let ctx = NSGraphicsContext.current!.cgContext
    ctx.saveGState()
    ctx.addPath(path.cgPath)
    ctx.setLineWidth(width)
    ctx.setLineCap(.round)
    ctx.setLineJoin(.round)
    ctx.replacePathWithStrokedPath()
    ctx.clip()
    gradient.draw(in: path.bounds.insetBy(dx: -width, dy: -width), angle: angle)
    ctx.restoreGState()
}

guard let out = CommandLine.arguments.dropFirst().first else {
    FileHandle.standardError.write("usage: swift scripts/notifier-icon.swift out.png\n".data(using: .utf8)!)
    exit(2)
}
let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(size), pixelsHigh: Int(size), bitsPerSample: 8,
                           samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
                           bytesPerRow: 0, bitsPerPixel: 0)!
NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
let ctx = NSGraphicsContext.current!.cgContext

// Body: the macOS icon grid's 824 pt rounded square, with a soft drop shadow.
let body = NSRect(x: 100, y: 100, width: 824, height: 824)
let bodyPath = NSBezierPath(roundedRect: body, xRadius: 186, yRadius: 186)
ctx.saveGState()
ctx.setShadow(offset: CGSize(width: 0, height: -14), blur: 36, color: NSColor.black.withAlphaComponent(0.45).cgColor)
rgb(0x161B27).setFill()
bodyPath.fill()
ctx.restoreGState()
ctx.saveGState()
bodyPath.addClip()
NSGradient(colors: [rgb(0x2A3350), rgb(0x161B27), rgb(0x0E121B)], atLocations: [0, 0.55, 1],
           colorSpace: .deviceRGB)!.draw(in: body, angle: -90)
// A faint accent glow behind the active pane.
NSGradient(colors: [accent.withAlphaComponent(0.30), accent.withAlphaComponent(0)])!
    .draw(fromCenter: NSPoint(x: 360, y: 560), radius: 0, toCenter: NSPoint(x: 360, y: 560), radius: 420, options: [])
ctx.restoreGState()
// Hairline rim, lighter at the top.
let rim = NSBezierPath(roundedRect: body.insetBy(dx: 1.5, dy: 1.5), xRadius: 185, yRadius: 185)
rim.lineWidth = 3
strokeGradient(rim, width: 3, NSGradient(colors: [NSColor.white.withAlphaComponent(0.22), NSColor.white.withAlphaComponent(0.03)])!,
               angle: -90)

// Panes: one tall active pane on the left, two stacked on the right (a tmux split).
let gap: CGFloat = 34
let inner = body.insetBy(dx: 104, dy: 104)
let leftW = (inner.width - gap) * 0.56
let active = NSRect(x: inner.minX, y: inner.minY, width: leftW, height: inner.height)
let rightX = active.maxX + gap, rightW = inner.maxX - rightX
let paneH = (inner.height - gap) / 2
let top = NSRect(x: rightX, y: inner.minY + paneH + gap, width: rightW, height: paneH)
let bottom = NSRect(x: rightX, y: inner.minY, width: rightW, height: paneH)
let radius: CGFloat = 40

for pane in [top, bottom] {
    let p = NSBezierPath(roundedRect: pane, xRadius: radius, yRadius: radius)
    rgb(0x232B3E, 0.92).setFill()
    p.fill()
    rgb(0x3A4560).setStroke()
    p.lineWidth = 4
    p.stroke()
    // Dim text lines.
    for (i, w) in [0.62, 0.42].enumerated() {
        let y = pane.maxY - 62 - CGFloat(i) * 44
        let line = NSBezierPath(roundedRect: NSRect(x: pane.minX + 40, y: y, width: (pane.width - 80) * w, height: 16),
                                xRadius: 8, yRadius: 8)
        rgb(0x4B5569).setFill()
        line.fill()
    }
}

// Active pane: accent gradient border and a prompt.
let activePath = NSBezierPath(roundedRect: active, xRadius: radius, yRadius: radius)
ctx.saveGState()
ctx.setShadow(offset: .zero, blur: 40, color: accent.withAlphaComponent(0.55).cgColor)
rgb(0x1E2538).setFill()
activePath.fill()
ctx.restoreGState()
NSGradient(colors: [rgb(0x232B44), rgb(0x1A2031)])!.draw(in: activePath, angle: -90)
strokeGradient(activePath, width: 9, NSGradient(colors: [cyan, accent])!, angle: -60)

// Prompt chevron and cursor.
let chevron = NSBezierPath()
let cx = active.minX + 70, cy = active.maxY - 132
chevron.move(to: NSPoint(x: cx, y: cy + 44))
chevron.line(to: NSPoint(x: cx + 42, y: cy))
chevron.line(to: NSPoint(x: cx, y: cy - 44))
chevron.lineWidth = 22
chevron.lineCapStyle = .round
chevron.lineJoinStyle = .round
strokeGradient(chevron, width: 22, NSGradient(colors: [cyan, accent])!, angle: -90)
let cursor = NSBezierPath(roundedRect: NSRect(x: cx + 78, y: cy - 34, width: 66, height: 20), xRadius: 10, yRadius: 10)
cyan.setFill()
cursor.fill()
// Reply lines in the active pane.
for (i, w) in [0.78, 0.6, 0.7, 0.38].enumerated() {
    let y = cy - 120 - CGFloat(i) * 52
    let line = NSBezierPath(roundedRect: NSRect(x: active.minX + 70, y: y, width: (active.width - 140) * w, height: 18),
                            xRadius: 9, yRadius: 9)
    (i == 0 ? rgb(0xBAC4DB, 0.85) : rgb(0x7B8499, 0.8)).setFill()
    line.fill()
}

// Notice dot on the active pane's top-right corner: a green "done" badge with a check.
let dotC = NSPoint(x: active.maxX - 6, y: active.maxY - 6), dotR: CGFloat = 62
ctx.saveGState()
ctx.setShadow(offset: CGSize(width: 0, height: -6), blur: 22, color: NSColor.black.withAlphaComponent(0.5).cgColor)
let ring = NSBezierPath(ovalIn: NSRect(x: dotC.x - dotR - 12, y: dotC.y - dotR - 12, width: (dotR + 12) * 2, height: (dotR + 12) * 2))
rgb(0x121722).setFill()
ring.fill()
ctx.restoreGState()
let dot = NSBezierPath(ovalIn: NSRect(x: dotC.x - dotR, y: dotC.y - dotR, width: dotR * 2, height: dotR * 2))
NSGradient(colors: [rgb(0x9BEBC2), green, rgb(0x4FBF8A)], atLocations: [0, 0.5, 1], colorSpace: .deviceRGB)!
    .draw(in: dot, angle: -90)
let check = NSBezierPath()
check.move(to: NSPoint(x: dotC.x - 27, y: dotC.y + 2))
check.line(to: NSPoint(x: dotC.x - 7, y: dotC.y - 19))
check.line(to: NSPoint(x: dotC.x + 28, y: dotC.y + 21))
check.lineWidth = 15
check.lineCapStyle = .round
check.lineJoinStyle = .round
rgb(0x10261B).setStroke()
check.stroke()

NSGraphicsContext.restoreGraphicsState()
guard let png = rep.representation(using: .png, properties: [:]) else { exit(1) }
try png.write(to: URL(fileURLWithPath: out))
