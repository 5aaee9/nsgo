### Added

- `nsgo build -target ios -sign -` signs an IPA without `sign.profile` ad hoc, each bundle claiming the app group it uses, for AltStore and SideStore to register before they sign it again.
