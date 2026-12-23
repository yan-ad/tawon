import SwiftUI

/// Tabs in the manner of the system tab bar: equal widths in one trough, the selected one on glass.
struct EditorTabBar: View {
    @Bindable var state: AppState
    @Namespace private var selection

    var body: some View {
        HStack(spacing: 6) {
            GeometryReader { geometry in
                let count = CGFloat(max(state.tabs.count, 1))
                let width = max((geometry.size.width - 4) / count, 112)
                ScrollViewReader { proxy in
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 0) {
                            ForEach(Array(state.tabs.enumerated()), id: \.element.id) { index, tab in
                                EditorTabItem(
                                    state: state, tab: tab, number: index + 1,
                                    isSelected: tab.id == state.selectedTabID,
                                    isAlone: state.tabs.count == 1,
                                    hidesSeparator: index == state.tabs.count - 1 || isNextToSelection(index),
                                    selection: selection
                                )
                                .frame(width: width)
                                .id(tab.id)
                            }
                        }
                        .padding(2)
                    }
                    .onChange(of: state.selectedTabID, initial: true) { _, id in
                        if let id { proxy.scrollTo(id) }
                    }
                }
            }
            .frame(height: 30)
            // A single tab reads as the window title, so it gets no trough.
            .background(Capsule().fill(state.tabs.count > 1 ? TawonTheme.trough : .clear))
            .clipShape(Capsule())

            ChromeIconButton(icon: "plus", help: AppCommand.newQuery.help(), size: 28, glyph: 13) { state.perform(.newQuery) }
        }
        .animation(.snappy(duration: 0.2), value: state.selectedTabID)
        .animation(.snappy(duration: 0.2), value: state.tabs.count)
    }

    private func isNextToSelection(_ index: Int) -> Bool {
        guard let selected = state.tabs.firstIndex(where: { $0.id == state.selectedTabID }) else { return false }
        return index == selected || index + 1 == selected
    }
}

private struct EditorTabItem: View {
    let state: AppState
    @Bindable var tab: WorkspaceTab
    let number: Int
    let isSelected: Bool
    let isAlone: Bool
    let hidesSeparator: Bool
    let selection: Namespace.ID
    @LocalState private var isHovered = false

    private var connection: ConnectionConfig? { state.connection(for: tab.connectionId) }
    private var isDirty: Bool { tab.totalStagedChanges > 0 || (tab.kind == .queryConsole && tab.isModified) }

    var body: some View {
        ZStack {
            HStack(spacing: 5) {
                if tab.isRunning {
                    ProgressView().controlSize(.mini)
                } else {
                    Image(systemName: tab.kind.symbolName)
                        .font(.system(size: 10.5))
                        .foregroundStyle(TawonTheme.connectionTint(for: connection) ?? TawonTheme.mutedForeground)
                }
                Text(tab.title)
                    .font(.system(size: 12, weight: isSelected ? .medium : .regular))
                    .foregroundStyle(isSelected ? .primary : .secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                if connection?.readOnly == true {
                    Image(systemName: "lock.fill").font(.system(size: 8)).foregroundStyle(.tertiary)
                }
            }
            .padding(.horizontal, 28)

            HStack {
                // The unsaved dot gives way to the close button on hover, as in document windows.
                ZStack {
                    if isHovered {
                        Button { state.closeTab(tab) } label: {
                            Image(systemName: "xmark")
                                .font(.system(size: 8.5, weight: .bold))
                                .foregroundStyle(.secondary)
                                .frame(width: 16, height: 16)
                        }
                        .buttonStyle(ChromeButtonStyle())
                        .help(AppCommand.closeTab.help())
                    } else if isDirty {
                        Circle().fill(.secondary).frame(width: 6, height: 6)
                    }
                }
                .frame(width: 16)
                Spacer()
                if !isAlone, number <= 8 {
                    Text("⌘\(number)").font(.system(size: 10.5)).foregroundStyle(.tertiary)
                }
            }
            .padding(.leading, 6)
            .padding(.trailing, 10)
        }
        .frame(height: 26)
        .background {
            if isSelected, !isAlone {
                Capsule()
                    .fill(TawonTheme.selectedTab)
                    .glassEffect(.regular, in: .capsule)
                    .matchedGeometryEffect(id: "selected", in: selection)
            } else if isHovered, !isAlone {
                Capsule().fill(TawonTheme.accentFill)
            }
        }
        .overlay(alignment: .trailing) {
            if !hidesSeparator, !isHovered { HairlineDivider(vertical: true).frame(height: 13) }
        }
        .contentShape(Capsule())
        .onHover { isHovered = $0 }
        .onTapGesture { state.select(tab) }
        .draggable(tab.id.uuidString)
        .dropDestination(for: String.self) { ids, _ in
            guard let from = state.tabs.firstIndex(where: { $0.id.uuidString == ids.first }),
                  let to = state.tabs.firstIndex(where: { $0.id == tab.id }), from != to else { return false }
            state.tabs.move(fromOffsets: IndexSet(integer: from), toOffset: to > from ? to + 1 : to)
            return true
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(isDirty ? "\(tab.title), unsaved" : tab.title)
        .accessibilityAddTraits(isSelected ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction { state.select(tab) }
        .accessibilityAction(named: "Close") { state.closeTab(tab) }
        .help([connection?.name, tab.database, tab.title].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " / "))
        .contextMenu {
            Button("Close") { state.closeTab(tab) }
            Button("Close Others") { state.closeOtherTabs(than: tab) }
            Button("Reopen Closed Tab") { state.reopenClosedTab() }.disabled(state.closedTabs.isEmpty)
            Divider()
            Button("Locate in Sidebar") {
                state.select(tab)
                state.locateActiveTab()
            }
            .disabled(connection == nil)
        }
    }
}

extension WorkspaceTabKind {
    var symbolName: String {
        switch self {
        case .queryConsole: "terminal"
        case .tableData: "tablecells"
        case .tableStructure: "pencil.and.ruler"
        case .erDiagram: "point.3.connected.trianglepath.dotted"
        case .redisBrowser: "key"
        case .serverMonitor: "waveform.path.ecg"
        case .mongoBrowser: "doc.on.doc"
        case .queryBuilder: "square.grid.2x2"
        }
    }
}
