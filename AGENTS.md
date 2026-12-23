# Tawon Engineering Guide

## Skills

- For any Go coding, review, debugging, or setup task under `engine/`, always load the `golang-how-to` skill first and follow its recommended skill combination.

## Architecture Invariants

- Keep all database connectivity, dialect logic, SQL analysis, and driver pools in `engine/` (Go).
- Keep the Swift macOS app (`app/`) purely native (SwiftUI + AppKit/TextKit 2, min macOS 26) with zero WebViews.
- Credentials live in macOS Keychain on the Swift side and are transmitted per session over the private Unix Domain Socket protected by an ephemeral session token and `0600` file permissions.
- Every database engine registers its capabilities and defaults in `engine/internal/manifest` and its SQL quoting/DDL rules in `engine/internal/dialect`.
