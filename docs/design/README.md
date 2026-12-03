# penciled design assets

Staged design assets for penciled (`docs/DESIGN.md` is the spec). Everything
here gets embedded in the Go binary with `embed.FS`; nothing loads from
outside.

| Here | Goes to (in the repo) |
|---|---|
| `docs/DESIGN.md` §9 | The top of `internal/web/static/penciled.css` at M3 (`:root` tokens, dark-mode overrides, `@font-face` rules) |
| `docs/design/components.css` | The rest of `internal/web/static/penciled.css`. Zero hardcoded hex colors outside `@media print`; all theme values come from the `:root` block. Public page styles are needed at M3, admin and day sheet at M6 and M7 |
| `fonts/*.woff2`, `fonts/OFL-*.txt` | `internal/web/static/fonts/`. Latin subset, weights 200 to 800. Load `Atkinson Hyperlegible Next` everywhere; load `Atkinson Hyperlegible Mono` only in the admin layout (never on public booking pages) |
| `icons/*.svg`, `icons/LICENSE` | `internal/web/static/icons/`, drawn inline in the templates so `currentColor` works. Lucide 0.460.0, ISC |
| `app-icon/icon.svg` | The favicon of the admin |
| `app-icon/*.png` | Only if the admin gets a web app manifest |
| `logo/penciled-mark.svg`, `-on-dark.svg` | Inline in the admin header, 24px |
| `logo/penciled-logo.svg`, `-on-dark.svg` | README, docs, the sign-in page |
| `logo/penciled-mark-white.svg` | On a brand fill |
| `preview.html` | Local design-review showcase (not embedded in the Go binary) |

A booking page shows the owner's business name, not this logo. penciled is
named once, small, at the foot of the page.
