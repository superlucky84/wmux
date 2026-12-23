// wmux-notifier posts one macOS notification as the wmux app, so notices carry wmux's name and icon and have their
// own entry in System Settings > Notifications (osascript notices show as Script Editor). The daemon runs it from
// libexec/wmux-notifier.app next to bin/wmux (docs/notifications/DESIGN.md).
//
//   wmux-notifier --body TEXT [--title TITLE] [--subtitle TEXT] [--thread ID]
//   wmux-notifier --register  (register with Launch Services without requesting permission)
//
// Exit: 0 posted, 2 not allowed (denied in System Settings, or the app sits in a temporary folder), 3 post failed,
// 4 no answer to the permission request in time, 64 usage. Launched without --body (for example when a notice is
// clicked) it exits at once.
import CoreServices
import Foundation
import UserNotifications

var title = "wmux", body = "", subtitle = "", thread = ""
var registerOnly = false
var args = CommandLine.arguments.dropFirst().makeIterator()
while let arg = args.next() {
    switch arg {
    case "--register": registerOnly = true
    case "--title": title = args.next() ?? title
    case "--body": body = args.next() ?? ""
    case "--subtitle": subtitle = args.next() ?? ""
    case "--thread": thread = args.next() ?? ""
    case "--version":
        print(Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")
        exit(0)
    default:
        if arg.hasPrefix("-psn_") { continue } // Finder/LaunchServices process serial number
        FileHandle.standardError.write("wmux-notifier: unknown argument \(arg)\n".data(using: .utf8)!)
        exit(64)
    }
}
if body.isEmpty && !registerOnly { exit(0) }

func finish(_ code: Int32, _ message: String = "") -> Never {
    if !message.isEmpty { FileHandle.standardError.write(("wmux-notifier: " + message + "\n").data(using: .utf8)!) }
    exit(code)
}

// Direct execution from wmux bypasses Launch Services. Repair a missing entry
// (e.g. after an OS update) before asking for authorization. Passing false
// skips unchanged registrations. A failed install-time attempt (e.g. over SSH)
// must not prevent a later send in the user's graphical session.
let status = LSRegisterURL(Bundle.main.bundleURL as CFURL, false)
if registerOnly {
    if status != noErr { finish(3, "registration failed (OSStatus \(status))") }
    exit(0)
}

let center = UNUserNotificationCenter.current()
// The first run asks for permission; the answer may take a while, later runs return at once.
center.requestAuthorization(options: [.alert, .sound]) { granted, error in
    guard granted else { finish(2, "notifications are not allowed: \(error?.localizedDescription ?? "denied")") }
    let content = UNMutableNotificationContent()
    content.title = title
    content.body = body
    if !subtitle.isEmpty { content.subtitle = subtitle }
    if !thread.isEmpty { content.threadIdentifier = thread }
    content.sound = .default // silenced per app in System Settings > Notifications > wmux
    center.add(UNNotificationRequest(identifier: UUID().uuidString, content: content, trigger: nil)) { error in
        if let error { finish(3, "post failed: \(error.localizedDescription)") }
        // Let the notification server take it before the process goes away.
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { finish(0) }
    }
}
DispatchQueue.main.asyncAfter(deadline: .now() + 120) { finish(4, "no answer to the permission request") }
dispatchMain()
