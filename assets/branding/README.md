# Universal-Code Brand Mark

`traverse-board-mark.png` is the canonical Universal-Code icon. The illustration
shows a girl looking through a magnifying glass at a ladybug on her laptop.

- The supplied 427×420 RGBA PNG is fully opaque and stored byte for byte.
- Its SHA-256 is `1dcbf5eb1f6037a53d6997e6c0a3dad80eb2ff47ad399d9b31e02d25f46cb1e8`.

The generator scales the full frame to each square icon's width, rounds the
height to the nearest pixel and centers it with transparent rows where needed.
It preserves the hand-drawn border and corners. The 512px Web mark and the
300px and 600px Windows PNGs use adaptive indexed color to reduce file size.

Run the following command on Windows with PowerShell and Go installed to
regenerate all tracked derivatives, including both desktop resource objects.

```powershell
pwsh ./scripts/generate-brand-assets.ps1
```
