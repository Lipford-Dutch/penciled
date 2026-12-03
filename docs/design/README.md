# penciled assets

Built 2026-12-03 against main@b62d89f (plans only, no code yet). Review in the
penciled design system first.

Everything here gets embedded in the binary with `embed.FS`; nothing loads
from outside.

| Here | Goes to (in the repo) |
|---|---|
| `DESIGN.md` | `docs/DESIGN.md`, with a line for it under Pointers in `AGENTS.md`, written like the other pointers there |
| `DESIGN.md` section 9 | The top of `internal/web/static/penciled.css` at M3 |
| `components.css` | The rest of `internal/web/static/penciled.css`. It has no hex values; colors come from the `:root` block. The public page styles are needed at M3, the admin and day sheet at M6 and M7 |
| `fonts/*.woff2`, `fonts/OFL-*.txt` | `internal/web/static/fonts/`. Latin subset, weights 200 to 800. The file names match the `@font-face` rules in section 9 |
| `icons/*.svg`, `icons/LICENSE` | `internal/web/static/icons/`, drawn inline in the templates so `currentColor` works. Lucide 0.460.0, ISC |
| `app-icon/icon.svg` | The favicon of the admin |
| `app-icon/*.png` | Only if the admin gets a web app manifest |
| `logo/penciled-mark.svg` | Inline in the admin header, 24px |
| `logo/penciled-logo.svg`, `-on-dark` | README, docs, the sign-in page |
| `logo/penciled-mark-white.svg` | On a brand fill |

A booking page shows the owner's business name, not this logo. penciled is
named once, small, at the foot of the page.
