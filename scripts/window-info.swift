// Prints on-screen windows owned by Voicer with their layer and sharing state.
//
//   swift scripts/window-info.swift [owner-substring]
//
// The overlay is expected to have layer 3 (floating) and sharing=0
// (excluded from screen capture). Used by scripts/check-overlay.sh.
import CoreGraphics
import Foundation

let target = CommandLine.arguments.count > 1
    ? CommandLine.arguments[1].lowercased()
    : "voicer"

guard let list = CGWindowListCopyWindowInfo(
    [.optionOnScreenOnly, .excludeDesktopElements],
    kCGNullWindowID
) as? [[String: Any]] else {
    FileHandle.standardError.write(Data("cannot read window list\n".utf8))
    exit(1)
}

var found = false
for window in list {
    let owner = (window[kCGWindowOwnerName as String] as? String) ?? ""
    let name = (window[kCGWindowName as String] as? String) ?? ""
    guard owner.lowercased().contains(target) || name.lowercased().contains(target) else {
        continue
    }
    found = true
    let layer = window[kCGWindowLayer as String] ?? "?"
    let sharing = window[kCGWindowSharingState as String] ?? "?"
    let alpha = window[kCGWindowAlpha as String] ?? "?"
    let bounds = window[kCGWindowBounds as String] ?? "?"
    print("owner=\(owner) name=\(name) layer=\(layer) sharing=\(sharing) alpha=\(alpha) bounds=\(bounds)")
}

if !found {
    FileHandle.standardError.write(Data("no on-screen windows matching \(target)\n".utf8))
    exit(2)
}
