// macOS: swift scripts/render-brand.swift input.svg output.png [width] [height]
// Uses the system SVG renderer; no package installation is needed.
import AppKit
import Foundation

let arguments = CommandLine.arguments
guard arguments.count >= 3 else {
    fatalError("Usage: render-brand.swift input.svg output.png [width] [height]")
}
let width = arguments.count > 3 ? Int(arguments[3]) ?? 1024 : 1024
let height = arguments.count > 4 ? Int(arguments[4]) ?? width : width
guard width > 0, height > 0,
      let source = NSImage(contentsOfFile: arguments[1]),
      let bitmap = NSBitmapImageRep(
          bitmapDataPlanes: nil, pixelsWide: width, pixelsHigh: height,
          bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true,
          isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0
      ),
      let context = NSGraphicsContext(bitmapImageRep: bitmap) else {
    fatalError("Cannot render the SVG at the requested size")
}
NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = context
context.imageInterpolation = .high
source.draw(in: NSRect(x: 0, y: 0, width: width, height: height), from: .zero, operation: .copy, fraction: 1)
NSGraphicsContext.restoreGraphicsState()
guard let data = bitmap.representation(using: .png, properties: [:]) else {
    fatalError("Cannot encode PNG")
}
let destination = URL(fileURLWithPath: arguments[2])
try FileManager.default.createDirectory(at: destination.deletingLastPathComponent(), withIntermediateDirectories: true)
try data.write(to: destination)
print("Rendered \(width)×\(height): \(destination.path)")
