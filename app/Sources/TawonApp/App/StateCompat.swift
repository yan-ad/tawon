import SwiftUI

/// Explicit alias to `SwiftUI.State<Value>` property wrapper so builds work identically
/// under both full Xcode and standalone macOS Command Line Tools (where `SwiftUIMacros` is absent).
public typealias LocalState<Value> = SwiftUI.State<Value>
