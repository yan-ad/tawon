import SwiftUI

struct ColumnPickerButton: View {
    let columns: [ColumnMeta]
    @Binding var hidden: Set<String>
    @LocalState private var isOpen = false
    @LocalState private var search = ""

    var body: some View {
        let visible = columns.filter { !hidden.contains($0.name) }.count
        Button { isOpen.toggle() } label: {
            ChromeGlyph(icon: "rectangle.split.3x1", glyph: 12)
        }
        .buttonStyle(ChromeButtonStyle(isActive: visible < columns.count))
        .help(visible < columns.count ? "Columns: \(visible) of \(columns.count) shown" : "Choose visible columns")
        .accessibilityLabel("Choose visible columns")
        .popover(isPresented: $isOpen, arrowEdge: .bottom) {
            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    SearchField(text: $search, prompt: "Search columns…")
                    Button("Show All") { hidden.removeAll() }.controlSize(.small).disabled(hidden.isEmpty)
                }
                ScrollView {
                    VStack(alignment: .leading, spacing: 5) {
                        ForEach(columns.filter { search.isEmpty || $0.name.localizedCaseInsensitiveContains(search) }, id: \.name) { column in
                            Toggle(isOn: Binding(
                                get: { !hidden.contains(column.name) },
                                set: { if $0 { hidden.remove(column.name) } else { hidden.insert(column.name) } }
                            )) {
                                HStack {
                                    Text(column.name)
                                    Spacer()
                                    Text(column.dataType).foregroundStyle(TawonTheme.mutedForeground)
                                }
                                .font(.system(size: 12))
                            }
                            .toggleStyle(.checkbox)
                        }
                    }
                    .frame(maxWidth: .infinity)
                }
                .frame(maxHeight: 260)
            }
            .padding(10)
            .frame(width: 280)
        }
    }
}
