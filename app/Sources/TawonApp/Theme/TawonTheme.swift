import AppKit
import SwiftUI

public enum AppAppearance: String, CaseIterable, Identifiable, Sendable {
    case system
    case dark
    case light

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .system: return "System"
        case .dark: return "Dark"
        case .light: return "Light"
        }
    }

    public var icon: String {
        switch self {
        case .system: return "circle.lefthalf.filled"
        case .dark: return "moon.fill"
        case .light: return "sun.max.fill"
        }
    }

    public var colorScheme: ColorScheme? {
        switch self {
        case .system: return nil
        case .dark: return .dark
        case .light: return .light
        }
    }
}

/// Adaptive design tokens for both Dark and Light appearances.
public enum TawonTheme {
    // Semantic accents
    public static let runGreen = Color(hex: 0x34C759)
    public static let explainCyan = Color(hex: 0x32ADE6)
    public static let warningAmber = Color(hex: 0xFF9F0A)
    public static let prodRed = Color(hex: 0xFF453A)
    public static let accentBlue = Color(hex: 0x0A84FF)

    // Neutral workspace surfaces. Flat and opaque: bars, tabs, and panes are separated by hairlines only.
    public static let nsBackground = adaptiveNSColor(dark: rgb(19, 20, 22), light: rgb(255, 255, 255))
    public static let nsForeground = adaptiveNSColor(dark: rgb(215, 215, 219), light: rgb(10, 10, 10))
    public static let nsMutedForeground = adaptiveNSColor(dark: rgb(151, 152, 157), light: rgb(115, 115, 115))
    public static let nsBorder = adaptiveNSColor(dark: rgb(110, 110, 114, 0.28), light: rgb(229, 229, 229))

    public static let background = Color(nsColor: nsBackground)
    public static let foreground = Color(nsColor: nsForeground)
    public static let mutedForeground = Color(nsColor: nsMutedForeground)
    public static let border = Color(nsColor: nsBorder)
    /// Hover and active state of controls. Translucent, so it works on the island and on the window canvas.
    public static let accentFill = Color(nsColor: adaptiveNSColor(dark: rgb(255, 255, 255, 0.10), light: rgb(0, 0, 0, 0.07)))
    /// Recess behind the tabs and inside search fields.
    public static let trough = Color(nsColor: adaptiveNSColor(dark: rgb(0, 0, 0, 0.22), light: rgb(0, 0, 0, 0.06)))
    public static let selectedTab = Color(nsColor: adaptiveNSColor(dark: rgb(255, 255, 255, 0.13), light: rgb(255, 255, 255, 0.75)))
    public static let islandRadius: CGFloat = 12
    public static let islandGap: CGFloat = 8
    public static let muted = Color(nsColor: adaptiveNSColor(dark: rgb(42, 42, 45), light: rgb(245, 245, 245)))
    public static let violet = Color(hex: 0x8B5CF6)
    public static let sky = Color(hex: 0x0EA5E9)
    public static let amber = Color(hex: 0xF59E0B)
    public static let teal = Color(hex: 0x14B8A6)
    public static let orange = Color(hex: 0xF97316)

    public static let canvasBg = background
    public static let cardStroke = border
    public static let subtleDivider = border

    // Adaptive NSColor palette for AppKit SQL Editor & NSTableView
    public static let nsEditorBg = nsBackground
    public static let nsGutterBg = nsBackground
    public static let nsGutterBorder = nsBorder
    public static let nsGridBg = nsBackground
    public static let nsGridLine = nsBorder
    public static let nsActiveLineBg = adaptiveNSColor(
        dark: NSColor.white.withAlphaComponent(0.05),
        light: NSColor.black.withAlphaComponent(0.04)
    )
    public static let nsStatementBorder = adaptiveNSColor(
        dark: NSColor(srgbRed: 0x34/255.0, green: 0xC7/255.0, blue: 0x59/255.0, alpha: 0.55),
        light: NSColor(srgbRed: 0x1F/255.0, green: 0x9D/255.0, blue: 0x55/255.0, alpha: 0.55)
    )
    // Adaptive SQL Syntax Colors
    public static let nsSyntaxKeyword = adaptiveNSColor(
        dark: NSColor(srgbRed: 0x7A/255.0, green: 0xA8/255.0, blue: 0xFF/255.0, alpha: 1),
        light: NSColor(srgbRed: 0x00/255.0, green: 0x51/255.0, blue: 0xD5/255.0, alpha: 1)
    )
    public static let nsSyntaxIdentifier = adaptiveNSColor(
        dark: NSColor(srgbRed: 0xEC/255.0, green: 0x9A/255.0, blue: 0x76/255.0, alpha: 1),
        light: NSColor(srgbRed: 0xB3/255.0, green: 0x47/255.0, blue: 0x1E/255.0, alpha: 1)
    )
    public static let nsSyntaxString = adaptiveNSColor(
        dark: NSColor(srgbRed: 0x8C/255.0, green: 0xD1/255.0, blue: 0x84/255.0, alpha: 1),
        light: NSColor(srgbRed: 0x1B/255.0, green: 0x7F/255.0, blue: 0x37/255.0, alpha: 1)
    )
    public static let nsSyntaxNumber = adaptiveNSColor(
        dark: NSColor(srgbRed: 0xD1/255.0, green: 0x8F/255.0, blue: 0xF0/255.0, alpha: 1),
        light: NSColor(srgbRed: 0x7B/255.0, green: 0x2C/255.0, blue: 0xBF/255.0, alpha: 1)
    )
    public static let nsSyntaxComment = adaptiveNSColor(
        dark: NSColor.secondaryLabelColor,
        light: NSColor.secondaryLabelColor
    )
    public static let nsSyntaxPunctuation = NSColor.labelColor
    public static let nsCaret = NSColor.controlAccentColor

    private static func rgb(_ r: CGFloat, _ g: CGFloat, _ b: CGFloat, _ a: CGFloat = 1) -> NSColor {
        NSColor(srgbRed: r / 255, green: g / 255, blue: b / 255, alpha: a)
    }

    private static func adaptiveNSColor(dark: NSColor, light: NSColor) -> NSColor {
        NSColor(name: nil) { appearance in
            let match = appearance.bestMatch(from: [.darkAqua, .vibrantDark, .aqua, .vibrantLight])
            return (match == .darkAqua || match == .vibrantDark) ? dark : light
        }
    }

    public static func engineTint(for kind: EngineKind) -> Color {
        switch kind {
        case .postgres: return Color(hex: 0x4A90E2)
        case .mysql: return Color(hex: 0x38B6E6)
        case .sqlite: return Color(hex: 0x5AC8FA)
        case .sqlserver: return Color(hex: 0xFF6961)
        case .clickhouse: return Color(hex: 0xFFD60A)
        case .oracle: return Color(hex: 0xFF3B30)
        case .elasticsearch: return Color(hex: 0x00BFB3)
        case .redis: return Color(hex: 0xFF453A)
        case .mongodb: return Color(hex: 0x30D158)
        case .cockroachdb: return Color(hex: 0x6933FF)
        case .redshift: return Color(hex: 0x8C4FFF)
        case .questdb: return Color(hex: 0xD14671)
        case .tidb: return Color(hex: 0xE30C34)
        case .starrocks: return Color(hex: 0x19A3FF)
        case .dolt: return Color(hex: 0x3F66FF)
        case .trino: return Color(hex: 0xDD00A1)
        case .libsql: return Color(hex: 0x4FF8D2)
        case .d1: return Color(hex: 0xF38020)
        case .meilisearch: return Color(hex: 0xFF5CAA)
        case .qdrant: return Color(hex: 0xDC244C)
        case .influxdb: return Color(hex: 0x22ADF6)
        case .couchdb: return Color(hex: 0xE42528)
        }
    }

    /// The color a connection paints on its tabs and editor toolbar: its own color, else its engine's.
    public static func connectionTint(for conn: ConnectionConfig?) -> Color? {
        guard let conn else { return nil }
        if let hex = conn.colorHex?.trimmingCharacters(in: CharacterSet(charactersIn: "# ")),
           hex.count == 6, let value = UInt32(hex, radix: 16) {
            return Color(hex: value)
        }
        return engineTint(for: conn.engine)
    }
}

public extension Color {
    init(hex: UInt32, alpha: Double = 1.0) {
        let r = Double((hex >> 16) & 0xFF) / 255.0
        let g = Double((hex >> 8) & 0xFF) / 255.0
        let b = Double(hex & 0xFF) / 255.0
        self.init(.sRGB, red: r, green: g, blue: b, opacity: alpha)
    }
}

extension View {
    /// Flat bordered fill used for bars and controls inside the specialist panes.
    func flatSurface(_ tint: Color? = nil) -> some View {
        background(tint ?? TawonTheme.accentFill, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
    }
}
