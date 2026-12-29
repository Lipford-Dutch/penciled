# penciled design assets

Logos, the app icon and the fonts. [DESIGN.md](../DESIGN.md) is the spec; the
stylesheet and the icons the pages use are in `internal/web/static/`.

| Here | Used for |
|---|---|
| `fonts/` | The documentation site (`docs/stylesheets/extra.css`). The binary embeds its own copy from `internal/web/static/fonts/` |
| `logo/penciled-mark.svg` | The documentation site's logo; the same file as the admin header's `internal/web/static/penciled-mark.svg` |
| `app-icon/icon.svg` | The documentation site's favicon; the same file as the admin's `internal/web/static/app-icon.svg` |
| The other files in `logo/` and `app-icon/` | Masters; nothing in the repository loads them |

A booking page shows the owner's business name, not this logo. penciled is
named once, small, at the foot of the page.
