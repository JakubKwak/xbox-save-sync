# xbox-save-sync

A simple tool for syncing Xenia emulator saves between devices using AWS S3.

Designed to allow simple cloud saves between PC and Steam Deck.

To build on Windows:
```
go build -o bin\xbox-save-sync.exe .\cmd\savesync
.\bin\xbox-save-sync.exe
```

To build for Linux:
```
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -o bin/xbox-save-sync-linux ./cmd/savesync
```
Then add as non-Steam game.

## Releases

Pre-built Windows (`xbox-save-sync.exe`) and Linux (`xbox-save-sync-linux`) binaries are published automatically via GitHub Actions on the **Releases** page.

To create a new release, push a version tag:
```
git tag v1.0.0
git push origin v1.0.0
```
You can also trigger the **Release** workflow manually from the GitHub Actions tab.
