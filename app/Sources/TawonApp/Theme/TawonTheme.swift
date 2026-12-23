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

/// Adaptive macOS 26 Liquid Glass design tokens supporting both Dark and Light appearances.
public enum TawonTheme {
    // Semantic accents
    public static let runGreen = Color(hex: 0x34C759)
    public static let explainCyan = Color(hex: 0x32ADE6)
    public static let warningAmber = Color(hex: 0xFF9F0A)
    public static let prodRed = Color(hex: 0xFF453A)
    public static let accentBlue = Color(hex: 0x0A84FF)

    // Adaptive surface tints for content cards beneath Liquid Glass chrome
    public static let canvasBg = Color(nsColor: nsEditorBg)
    public static let cardStroke = Color.primary.opacity(0.09)
    public static let subtleDivider = Color.primary.opacity(0.08)

    // Adaptive NSColor palette for AppKit SQL Editor & NSTableView
    public static let nsEditorBg = adaptiveNSColor(
        dark: NSColor(srgbRed: 0x16/255.0, green: 0x18/255.0, blue: 0x1D/255.0, alpha: 0.92),
        light: NSColor(srgbRed: 0xFA/255.0, green: 0xFB/255.0, blue: 0xFD/255.0, alpha: 0.96)
    )
    public static let nsGutterBg = adaptiveNSColor(
        dark: NSColor(srgbRed: 0x13/255.0, green: 0x15/255.0, blue: 0x19/255.0, alpha: 0.92),
        light: NSColor(srgbRed: 0xF2/255.0, green: 0xF4/255.0, blue: 0xF8/255.0, alpha: 0.96)
    )
    public static let nsGutterBorder = adaptiveNSColor(
        dark: NSColor.white.withAlphaComponent(0.08),
        light: NSColor.black.withAlphaComponent(0.08)
    )
    public static let nsActiveLineBg = adaptiveNSColor(
        dark: NSColor.white.withAlphaComponent(0.05),
        light: NSColor.black.withAlphaComponent(0.04)
    )
    public static let nsStatementBorder = adaptiveNSColor(
        dark: NSColor(srgbRed: 0x34/255.0, green: 0xC7/255.0, blue: 0x59/255.0, alpha: 0.55),
        light: NSColor(srgbRed: 0x1F/255.0, green: 0x9D/255.0, blue: 0x55/255.0, alpha: 0.55)
    )
    public static let nsGridBg = adaptiveNSColor(
        dark: NSColor(srgbRed: 0x16/255.0, green: 0x18/255.0, blue: 0x1D/255.0, alpha: 0.94),
        light: NSColor.textBackgroundColor
    )
    public static let nsGridLine = adaptiveNSColor(
        dark: NSColor.white.withAlphaComponent(0.07),
        light: NSColor.black.withAlphaComponent(0.07)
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
        }
    }

    public static func tabGlassTint(for conn: ConnectionConfig?) -> Color {
        guard let conn else { return .accentColor }
        switch conn.environment {
        case .production: return Color(hex: 0xBF5AF2)
        case .staging: return warningAmber
        default: return engineTint(for: conn.engine)
        }
    }
}

/// Native macOS translucent vibrancy backdrop so Liquid Glass controls refract rich depth.
public struct VisualEffectBackdrop: NSViewRepresentable {
    public var material: NSVisualEffectView.Material
    public var blendingMode: NSVisualEffectView.BlendingMode

    public init(
        material: NSVisualEffectView.Material = .underWindowBackground,
        blendingMode: NSVisualEffectView.BlendingMode = .behindWindow
    ) {
        self.material = material
        self.blendingMode = blendingMode
    }

    public func makeNSView(context: Context) -> NSVisualEffectView {
        let view = NSVisualEffectView()
        view.material = material
        view.blendingMode = blendingMode
        view.state = .active
        return view
    }

    public func updateNSView(_ nsView: NSVisualEffectView, context: Context) {
        nsView.material = material
        nsView.blendingMode = blendingMode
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
