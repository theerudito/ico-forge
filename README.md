# Icon Forge

A Windows desktop editor for an executable's icon and version details. Choose an unsigned `.exe` and a real `.ico`, select the fields you want, and export an executable. The source is never written to.

Selecting an executable keeps any fields you have already drafted, but does not import old version fields. Choose the fields you want in the new copy; use **×** to omit a field. Existing icon and version resources are replaced, not merged.

## Quick start

Requirements: Windows, Go 1.25+, Node.js 22+, npm, and Wails v2 CLI.

```powershell
cd frontend
npm install
cd ..
wails dev
```

To build a distributable application:

```powershell
wails build
```

The desktop binary is placed in `build/bin/`. To check the project:

```powershell
go test ./...
cd frontend
npm run build
```

## How it works

Icon Forge uses Windows resource APIs to remove all existing `RT_ICON`, `RT_GROUP_ICON`, and `RT_VERSION` entries (including named entries and every language) in the **new copy only**, then writes one new numeric icon group, its images, and one Unicode (`1200`) version in US English (`0409`). It preserves unrelated resource types. Numeric versions accept three or four dot-separated components such as `1.2.3` or `1.2.3.4` (each 0–65535); three-part text is preserved and the fourth numeric component is zero.

The separate `pe.SaveCopyWithRemovals` API retains strict merge semantics: it reads each existing version resource and rejects unsupported or conflicting metadata. The desktop app uses `pe.ReplaceCopy` instead, so malformed old version data does not prevent replacing it, and no old fields are silently inherited.

The Save dialog suggests the original filename without an `-edited` suffix. Choose a different directory or filename: saving **always refuses** to replace the loaded source, including hard-link and symbolic-link aliases. When another output file exists, the app asks for explicit confirmation (default: No). Choosing No or canceling leaves it unchanged. Confirmed replacements are built and validated in a temporary `.exe` in the destination directory before a same-volume Windows replacement; failures leave the old output intact and clean up the temporary file. New output paths are created exclusively.

## Limits and safety

- Supported Windows PE executables only (x86, x64, or ARM64); DLLs, malformed/unsupported PE files, and signed files are rejected. Editing a signed file would invalidate its certificate. Direct binding calls must use `.exe` and `.ico` input paths.
- The icon parser supports PNG and uncompressed or bitfields DIB images in `.ico` containers; unsupported or truncated icon images are rejected.
- All old icon images, icon groups, and versions are removed from the copy, including named and localized entries; unrelated resource types remain.
- Replacement intentionally discards old version values, including custom fields and unsupported layouts. The strict merge API still rejects these layouts rather than silently dropping data.
- COFF symbols and string tables are restored in the new copy when Windows resource updates relocate them. The original file and all its resources remain unchanged.
- Existing output destinations must be regular files, not directories or symbolic links. Replacement can fail when Windows denies access (for example, if another process holds the output open); the old file remains in place.
- This is a resource editor, not a repacker: executables with integrity checks, launchers, unusual PE layouts, or packed/protected images may reject edits or cease to run. Keep the source and test the exported executable before distribution.
