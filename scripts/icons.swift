import AppKit
import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers

let root = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
let iconset = root.appendingPathComponent("build/SayIt.iconset")
let sizes = root.appendingPathComponent("build/icons")
for folder in [iconset, sizes] {
    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
}
let master = NSImage(contentsOf: root.appendingPathComponent("assets/SayIt.svg"))!
let compact = NSImage(contentsOf: root.appendingPathComponent("assets/SayIt-small.svg"))!
func png(_ side: Int, inset: Int = 0) -> Data {
    let edge = side - 2 * inset
    let image = side <= 20 ? compact : master
    let context = CGContext(data: nil, width: side, height: side, bitsPerComponent: 8, bytesPerRow: side * 4,
                            space: CGColorSpace(name: CGColorSpace.sRGB)!,
                            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
    context.interpolationQuality = .high
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = NSGraphicsContext(cgContext: context, flipped: false)
    image.draw(in: NSRect(x: inset, y: inset, width: edge, height: edge))
    NSGraphicsContext.restoreGraphicsState()
    let data = NSMutableData()
    let output = CGImageDestinationCreateWithData(data, UTType.png.identifier as CFString, 1, nil)!
    CGImageDestinationAddImage(output, context.makeImage()!, nil)
    precondition(CGImageDestinationFinalize(output))
    return data as Data
}

for points in [16, 32, 128, 256, 512] {
    for scale in [1, 2] {
        let side = points * scale
        let name = "icon_\(points)x\(points)" + (scale == 2 ? "@2x" : "") + ".png"
        try png(side, inset: side / 20).write(to: iconset.appendingPathComponent(name))
    }
}

let entries = [16, 20, 24, 28, 30, 32, 36, 40, 44, 48, 60, 64, 72, 80, 96, 128, 256]
var header = Data([0, 0, 1, 0, UInt8(entries.count), 0])
var payload = Data()
for side in entries + [512, 1024] {
    let image = png(side)
    try image.write(to: sizes.appendingPathComponent("SayIt-\(side).png"))
    if side == 64 { try image.write(to: root.appendingPathComponent("web/public/say-it.png")) }
    if side == 256 { try image.write(to: root.appendingPathComponent("native/windows/SayIt.png")) }
    guard side <= 256 else { continue }
    let n = UInt8(truncatingIfNeeded: side)
    header.append(contentsOf: [n, n, 0, 0, 1, 0, 32, 0])
    for value in [image.count, 6 + entries.count * 16 + payload.count] {
        withUnsafeBytes(of: UInt32(value).littleEndian) { header.append(contentsOf: $0) }
    }
    payload.append(image)
}
try (header + payload).write(to: root.appendingPathComponent("native/windows/SayIt.ico"))
