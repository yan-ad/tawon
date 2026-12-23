import Foundation
import Security

/// Persists connection secrets securely in the native macOS Keychain.
public enum KeychainStore {
    private static let service = "com.tawon.desktop.credentials"

    public static func saveSecret(_ secret: String, account: String) {
        deleteSecret(account: account)
        guard !secret.isEmpty, let data = secret.data(using: .utf8) else { return }

        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        ]
        SecItemAdd(query as CFDictionary, nil)
    }

    public static func loadSecret(account: String) -> String? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne
        ]
        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        guard status == errSecSuccess, let data = item as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    public static func deleteSecret(account: String) {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account
        ]
        SecItemDelete(query as CFDictionary)
    }

    public static func passwordAccount(for connectionId: String) -> String {
        "\(connectionId).db.password"
    }

    public static func sshPasswordAccount(for connectionId: String) -> String {
        "\(connectionId).ssh.password"
    }

    public static func sshPassphraseAccount(for connectionId: String) -> String {
        "\(connectionId).ssh.passphrase"
    }

    public static func hydrateSecrets(into config: ConnectionConfig) -> ConnectionConfig {
        var copy = config
        if (copy.password ?? "").isEmpty {
            copy.password = loadSecret(account: passwordAccount(for: config.id))
        }
        if var ssh = copy.ssh, ssh.enabled {
            if (ssh.password ?? "").isEmpty {
                ssh.password = loadSecret(account: sshPasswordAccount(for: config.id))
            }
            if (ssh.passphrase ?? "").isEmpty {
                ssh.passphrase = loadSecret(account: sshPassphraseAccount(for: config.id))
            }
            copy.ssh = ssh
        }
        return copy
    }

    public static func persistSecrets(from config: ConnectionConfig) {
        if let pw = config.password, !pw.isEmpty {
            saveSecret(pw, account: passwordAccount(for: config.id))
        }
        if let ssh = config.ssh {
            if let spw = ssh.password, !spw.isEmpty {
                saveSecret(spw, account: sshPasswordAccount(for: config.id))
            }
            if let sph = ssh.passphrase, !sph.isEmpty {
                saveSecret(sph, account: sshPassphraseAccount(for: config.id))
            }
        }
    }

    public static func deleteAllSecrets(for connectionId: String) {
        deleteSecret(account: passwordAccount(for: connectionId))
        deleteSecret(account: sshPasswordAccount(for: connectionId))
        deleteSecret(account: sshPassphraseAccount(for: connectionId))
    }
}
