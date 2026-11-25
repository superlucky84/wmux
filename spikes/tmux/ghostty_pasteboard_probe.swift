import AppKit
import Foundation

func probePasteboard() -> [String: Any] {
    let writer = NSPasteboard.withUniqueName()
    defer { writer.releaseGlobally() }
    let reader = NSPasteboard(name: writer.name)
    let previous = "한글 이전 텍스트"
    let marker = "한글 복사 WMUX_CLIPBOARD_WIRE"
    let expected = Data(marker.utf8)

    writer.clearContents()
    let previousWritten = writer.setString(previous, forType: .string)
    let previousReadBack = reader.string(forType: .string) == previous
    let countBeforeDeclaration = reader.changeCount

    // Ghostty 1.4.0 declares the text/plain type before setting the data.
    writer.declareTypes([.string], owner: nil)
    let countAfterDeclaration = reader.changeCount
    let dataBeforeWrite = reader.data(forType: .string)
    let declarationChangedCount = countAfterDeclaration != countBeforeDeclaration
    let declarationHasNoText = dataBeforeWrite == nil || dataBeforeWrite?.isEmpty == true

    let wroteData = writer.setData(expected, forType: .string)
    let exactDataReadBack = reader.data(forType: .string) == expected
    let exactTextReadBack = reader.string(forType: .string).map { Data($0.utf8) } == expected
    let countChangedAfterData = reader.changeCount != countAfterDeclaration
    let verified = previousWritten && previousReadBack && declarationChangedCount &&
        declarationHasNoText && wroteData && exactDataReadBack && exactTextReadBack
    return [
        "schema_version": 1,
        "status": verified ? "private_pasteboard_lifecycle_verified" : "unverified",
        "macos_version": ProcessInfo.processInfo.operatingSystemVersionString,
        "pasteboard_scope": "unique_test_name",
        "general_pasteboard_accessed": false,
        "ghostty_app_started": false,
        "provider_submissions": 0,
        "pasteboard_text_type": NSPasteboard.PasteboardType.string.rawValue,
        "prior_fixture_text_written_and_read": previousWritten && previousReadBack,
        "declaration_changed_count": declarationChangedCount,
        "declaration_has_no_text_bytes": declarationHasNoText,
        "set_data_succeeded": wroteData,
        "data_write_changed_count_after_declaration": countChangedAfterData,
        "raw_utf8_matches": exactDataReadBack,
        "string_utf8_matches": exactTextReadBack,
        "fixture_utf8_bytes": expected.count,
    ]
}

let report = probePasteboard()
let data = try JSONSerialization.data(withJSONObject: report, options: [.prettyPrinted, .sortedKeys])
print(String(decoding: data, as: UTF8.self))
exit(report["status"] as? String == "private_pasteboard_lifecycle_verified" ? 0 : 1)
