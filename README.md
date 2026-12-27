# xbox-save-sync

A simple tool for syncing Xenia emulator and native Xbox 360 recompile saves between devices using AWS S3.

Designed to allow simple cloud saves between PC and Steam Deck.

(This was originally written exclusively for Xenia games but scope creep)

## Configuration

### 1. AWS Credentials (`.env`)
Copy `.env.example` to `.env` next to the executable (or in the working directory) and set your AWS credentials, bucket, region, and optional cloud prefix.

### 2. Device Save Paths (`config.json`)
Copy `config.example.json` to `config.json` on each device to configure your Xenia save directory and/or any natively recompiled Xbox 360 games:

```json
{
  "xenia_save_dir": "C:/Xenia/Emulators/Xenia Canary/content/E03000000FEC8996",
  "games": [
    {
      "id": "unleashed-recomp",
      "name": "Sonic Unleashed Recompiled",
      "path": "%APPDATA%/UnleashedRecomp/save"
    }
  ]
}
```

- Use the **same `id`** on every device (e.g. PC and Steam Deck) while pointing `path` to that device's local save directory.
- Paths support `~`, Windows `%VAR%` (e.g. `%APPDATA%`), and POSIX `$VAR` / `${VAR}` expansion.
- `xenia_save_dir` is optional if you only sync custom/recompiled games (and still falls back to `SAVE_DIR` in `.env` if `config.json` is not present).
- Local sync metadata (`meta.json`) is stored alongside `config.json` and automatically migrated from `<xenia_save_dir>/meta.json` if present (to support older versions).

## Building Locally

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
