// wintool: window metadata for tools/capture/capture.sh (adapted from
// research/spike-code/spike-tools/wintool.swift, trimmed to what the
// capture script reads). It never captures pixels: it lists the windows
// one process owns (CGWindowList), which needs no Screen Recording grant.
//   list <pid>    windows owned by pid, JSON lines: id, layer, onscreen,
//                 alpha, name, x, y, w, h
//   screens       NSScreen frames and the menu bar thickness
//   front         frontmost app and whether pid is active
import AppKit
import ApplicationServices
import CoreGraphics

func jsonLine(_ d: [String: Any]) {
    if let data = try? JSONSerialization.data(withJSONObject: d, options: [.sortedKeys]),
       let s = String(data: data, encoding: .utf8) {
        print(s)
    }
}

func windows(pid: Int32) -> [[String: Any]] {
    guard let info = CGWindowListCopyWindowInfo([.optionAll], kCGNullWindowID) as? [[String: Any]] else { return [] }
    return info.filter { ($0[kCGWindowOwnerPID as String] as? Int32) == pid }
}

let args = CommandLine.arguments
guard args.count >= 2 else { print("usage"); exit(2) }

switch args[1] {
case "list":
    let pid = Int32(args[2])!
    for w in windows(pid: pid) {
        let b = w[kCGWindowBounds as String] as? [String: Any] ?? [:]
        jsonLine([
            "id": w[kCGWindowNumber as String] ?? 0,
            "layer": w[kCGWindowLayer as String] ?? 0,
            "onscreen": w[kCGWindowIsOnscreen as String] ?? false,
            "alpha": w[kCGWindowAlpha as String] ?? 0,
            "name": w[kCGWindowName as String] ?? "",
            "x": b["X"] ?? 0, "y": b["Y"] ?? 0, "w": b["Width"] ?? 0, "h": b["Height"] ?? 0,
        ])
    }
case "screens":
    for s in NSScreen.screens {
        jsonLine(["frame": NSStringFromRect(s.frame), "visible": NSStringFromRect(s.visibleFrame),
                  "scale": s.backingScaleFactor, "name": s.localizedName,
                  "safeTop": s.safeAreaInsets.top])
    }
    print("statusBarThickness", NSStatusBar.system.thickness)
case "front":
    let f = NSWorkspace.shared.frontmostApplication
    print("frontmost: pid=\(f?.processIdentifier ?? -1) name=\(f?.localizedName ?? "?")")
    if args.count > 2, let pid = Int32(args[2]), let app = NSRunningApplication(processIdentifier: pid) {
        print("target active=\(app.isActive) hidden=\(app.isHidden)")
    }
default:
    print("unknown subcommand"); exit(2)
}
