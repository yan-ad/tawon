import AppKit
import SwiftUI

/// Borderless button used by every bar in the workspace: transparent, filled on hover or when active.
struct ChromeButtonStyle: ButtonStyle {
    var isActive = false

    func makeBody(configuration: Configuration) -> some View {
        ChromeButtonBody(configuration: configuration, isActive: isActive)
    }

    private struct ChromeButtonBody: View {
        let configuration: Configuration
        let isActive: Bool
        @Environment(\.isEnabled) private var isEnabled
        @LocalState private var isHovered = false

        var body: some View {
            configuration.label
                .background(
                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                        .fill(isActive || (isHovered && isEnabled) ? TawonTheme.accentFill : .clear)
                )
                .opacity(isEnabled ? (configuration.isPressed ? 0.7 : 1) : 0.4)
                .contentShape(Rectangle())
                .onHover { isHovered = $0 }
        }
    }
}

/// Square icon button.
struct ChromeIconButton: View {
    let icon: String
    let help: String
    var size: CGFloat = 24
    var glyph: CGFloat = 13
    var tint: Color = TawonTheme.foreground
    var isActive = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            ChromeGlyph(icon: icon, size: size, glyph: glyph, tint: tint)
        }
        .buttonStyle(ChromeButtonStyle(isActive: isActive))
        .help(help)
        .accessibilityLabel(help)
    }
}

struct ChromeGlyph: View {
    let icon: String
    var size: CGFloat = 24
    var glyph: CGFloat = 13
    var tint: Color = TawonTheme.foreground

    var body: some View {
        Image(systemName: icon)
            .font(.system(size: glyph))
            .foregroundStyle(tint)
            .frame(width: size, height: size)
    }
}

/// Icon plus 12pt text. The text can be hidden to save room.
struct ChromeLabel: View {
    let icon: String
    let title: String
    var showsTitle = true
    var height: CGFloat = 32
    var glyph: CGFloat = 14
    var tint: Color = TawonTheme.foreground
    var showsChevron = false

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: icon)
                .font(.system(size: glyph))
                .foregroundStyle(tint)
            if showsTitle {
                Text(title)
                    .font(.system(size: 12))
                    .lineLimit(1)
                    .fixedSize()
            }
            if showsChevron {
                Image(systemName: "chevron.down")
                    .font(.system(size: 8, weight: .semibold))
                    .foregroundStyle(TawonTheme.mutedForeground)
            }
        }
        .foregroundStyle(TawonTheme.foreground)
        .padding(.horizontal, height > 24 ? 8 : 6)
        .frame(height: height)
    }
}

extension View {
    /// Applies the flat bar look to a `Menu`.
    func chromeMenu(isActive: Bool = false) -> some View {
        menuStyle(.button)
            .buttonStyle(ChromeButtonStyle(isActive: isActive))
            .menuIndicator(.hidden)
            .fixedSize()
    }
}

struct HairlineDivider: View {
    var vertical = false

    var body: some View {
        Rectangle()
            .fill(TawonTheme.border)
            .frame(width: vertical ? 1 : nil, height: vertical ? nil : 1)
    }
}

/// Short separator between groups of toolbar buttons.
struct ToolbarSeparator: View {
    var body: some View {
        HairlineDivider(vertical: true)
            .frame(height: 14)
            .padding(.horizontal, 4)
    }
}

/// Pane divider with a wider grab area. Between islands it is the gap itself and only shows while in use.
struct PaneResizeHandle: View {
    @Binding var width: CGFloat
    let range: ClosedRange<CGFloat>
    var growsRightward = true
    var isGap = false
    @LocalState private var isHovering = false
    @LocalState private var startWidth: CGFloat?

    var body: some View {
        let isActive = isHovering || startWidth != nil
        Capsule()
            .fill(isGap ? TawonTheme.mutedForeground.opacity(isActive ? 0.6 : 0) : (isActive ? Color.accentColor : TawonTheme.border))
            .frame(width: isGap ? 3 : 1, height: isGap ? 36 : nil)
            .frame(width: isGap ? TawonTheme.islandGap : 1)
            .frame(maxHeight: .infinity)
            .overlay(
                Color.clear
                    .frame(width: 9)
                    .contentShape(Rectangle())
                    .pointerStyle(.columnResize)
                    .onHover { isHovering = $0 }
                    .gesture(
                        DragGesture(minimumDistance: 1, coordinateSpace: .global)
                            .onChanged { value in
                                let start = startWidth ?? width
                                startWidth = start
                                let delta = growsRightward ? value.translation.width : -value.translation.width
                                width = min(max(start + delta, range.lowerBound), range.upperBound)
                            }
                            .onEnded { _ in startWidth = nil }
                    )
            )
            .zIndex(1)
    }
}

/// Empty titlebar area: drags the window, and double-click follows the system titlebar setting.
struct WindowDragArea: NSViewRepresentable {
    func makeNSView(context: Context) -> NSView { DragView() }
    func updateNSView(_ nsView: NSView, context: Context) {}

    private final class DragView: NSView {
        override var mouseDownCanMoveWindow: Bool { false }

        override func mouseDown(with event: NSEvent) {
            guard event.clickCount == 2 else {
                window?.performDrag(with: event)
                return
            }
            switch UserDefaults.standard.string(forKey: "AppleActionOnDoubleClick") {
            case "Minimize": window?.performMiniaturize(nil)
            case "None": break
            default: window?.performZoom(nil)
            }
        }
    }
}

/// Grows the native titlebar to the height of the top bar so the traffic lights sit on its center line.
struct TrafficLightAligner: NSViewRepresentable {
    let barHeight: CGFloat

    func makeNSView(context: Context) -> NSView { AlignerView(barHeight: barHeight) }
    func updateNSView(_ nsView: NSView, context: Context) {}

    private final class AlignerView: NSView {
        let barHeight: CGFloat
        private var observers: [NSObjectProtocol] = []

        init(barHeight: CGFloat) {
            self.barHeight = barHeight
            super.init(frame: .zero)
        }

        required init?(coder: NSCoder) { fatalError("init(coder:) not supported") }

        isolated deinit {
            observers.forEach(NotificationCenter.default.removeObserver)
        }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            observers.forEach(NotificationCenter.default.removeObserver)
            observers = []
            guard let window else { return }
            for name in [NSWindow.didResizeNotification, NSWindow.didExitFullScreenNotification,
                         NSWindow.didBecomeKeyNotification, NSWindow.didResignKeyNotification] {
                observers.append(NotificationCenter.default.addObserver(forName: name, object: window, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated { self?.align() }
                })
            }
            align()
            DispatchQueue.main.async { [weak self] in self?.align() }
        }

        private func align() {
            guard let window, !window.styleMask.contains(.fullScreen),
                  let close = window.standardWindowButton(.closeButton),
                  let titlebar = close.superview, let container = titlebar.superview else { return }
            container.frame = NSRect(
                x: container.frame.minX, y: window.frame.height - barHeight,
                width: container.frame.width, height: barHeight
            )
            let buttons = [close, window.standardWindowButton(.miniaturizeButton), window.standardWindowButton(.zoomButton)].compactMap { $0 }
            for (index, button) in buttons.enumerated() {
                button.setFrameOrigin(NSPoint(
                    x: 18 + CGFloat(index) * 21,
                    y: (barHeight - button.frame.height) / 2
                ))
            }
        }
    }
}

/// Short-lived message in the bottom right corner for results that have no other place on screen.
struct StatusToast: View {
    let message: String
    @LocalState private var shown: String?

    var body: some View {
        Group {
            if let shown {
                Text(shown)
                    .font(.system(size: 12))
                    .foregroundStyle(TawonTheme.foreground)
                    .lineLimit(4)
                    .frame(maxWidth: 380, alignment: .leading)
                    .fixedSize(horizontal: true, vertical: true)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .glassEffect(.regular, in: .rect(cornerRadius: 14))
                    .onTapGesture { self.shown = nil }
                    .transition(.opacity)
            }
        }
        .padding(20)
        .task(id: message) {
            guard !message.isEmpty else { return }
            withAnimation(.easeOut(duration: 0.12)) { shown = message }
            try? await Task.sleep(for: .seconds(message.localizedCaseInsensitiveContains("fail") ? 7 : 3))
            guard !Task.isCancelled else { return }
            withAnimation(.easeOut(duration: 0.2)) { shown = nil }
        }
    }
}
