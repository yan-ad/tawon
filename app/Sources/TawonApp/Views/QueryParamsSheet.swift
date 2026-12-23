import SwiftUI

/// Native macOS 26 Liquid Glass parameter binding sheet for :param and {{param}} queries.
public struct QueryParamsSheet: View {
    @Bindable public var state: AppState
    public let tab: WorkspaceTab
    public let rawSQL: String
    public let params: [QueryParameter]
    public let onCancel: () -> Void

    @LocalState private var values: [String: String]

    public init(
        state: AppState,
        tab: WorkspaceTab,
        rawSQL: String,
        params: [QueryParameter],
        onCancel: @escaping () -> Void
    ) {
        self.state = state
        self.tab = tab
        self.rawSQL = rawSQL
        self.params = params
        self.onCancel = onCancel
        var initial: [String: String] = [:]
        for p in params {
            initial[p.name] = ""
        }
        _values = State(initialValue: initial)
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Image(systemName: "curlybraces")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(TawonTheme.accentBlue)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Bind Query Parameters")
                        .font(.headline)
                    Text("Enter values for detected SQL parameters (numbers, booleans, NULL, or text).")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer()
            }

            Form {
                ForEach(params) { param in
                    HStack {
                        Text(param.syntax)
                            .font(.system(size: 12, weight: .semibold, design: .monospaced))
                            .foregroundStyle(TawonTheme.explainCyan)
                            .frame(width: 140, alignment: .leading)
                        TextField("Value for \(param.name)", text: Binding(
                            get: { values[param.name] ?? "" },
                            set: { values[param.name] = $0 }
                        ))
                        .textFieldStyle(.roundedBorder)
                        .font(.system(size: 12, design: .monospaced))
                    }
                }
            }
            .formStyle(.grouped)
            .frame(minHeight: 120, maxHeight: 260)

            HStack {
                Spacer()
                Button("Cancel") {
                    onCancel()
                }
                .buttonStyle(.bordered)
                .keyboardShortcut(.cancelAction)

                Button("Execute Query") {
                    let boundValues = values
                    onCancel()
                    Task {
                        await state.executeWithParameters(tab: tab, rawSQL: rawSQL, values: boundValues)
                    }
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(18)
        .frame(width: 500)
    }
}
