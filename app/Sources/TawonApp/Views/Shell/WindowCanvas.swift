import AppKit
import SwiftUI

/// Window backdrop: system vibrancy with a faint wash of the active connection's color. Production washes red.
struct WindowCanvas: View {
    let tint: Color?

    var body: some View {
        Vibrancy()
            .overlay {
                LinearGradient(colors: [(tint ?? .clear).opacity(0.17), (tint ?? .clear).opacity(0.05)], startPoint: .topLeading, endPoint: .bottomTrailing)
            }
            .animation(.easeInOut(duration: 0.35), value: tint)
            .ignoresSafeArea()
    }

    private struct Vibrancy: NSViewRepresentable {
        func makeNSView(context: Context) -> NSVisualEffectView {
            let view = NSVisualEffectView()
            view.material = .sidebar
            view.blendingMode = .behindWindow
            view.state = .followsWindowActiveState
            return view
        }

        func updateNSView(_ nsView: NSVisualEffectView, context: Context) {}
    }
}

extension View {
    /// Opaque rounded surface that holds content on the window canvas.
    func island() -> some View {
        background(TawonTheme.background)
            .clipShape(RoundedRectangle(cornerRadius: TawonTheme.islandRadius, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: TawonTheme.islandRadius, style: .continuous).strokeBorder(TawonTheme.border))
            .shadow(color: .black.opacity(0.12), radius: 5, y: 1)
    }
}
