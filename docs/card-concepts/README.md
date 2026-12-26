# Dashboard card concepts

Sample images exploring three directions for improving doorward's service tiles.
They use the live services (File Browser, ASCII Studio, Pharloom Map, Hallownest Map),
icons, accents and cover images; categories and favourites are illustrative sample data.

| Preview | Direction | Idea |
| --- | --- | --- |
| `01-refined-cards.png` | **Refined evolution** | Keeps the 2×2 grid and centered familiarity. Cards gain a left-aligned hierarchy, accent icon tile, status pills, meta chips and labelled Start / Stop / Open controls. Cover cards put the artwork on top with a tidy footer. |
| `02-bento-command-center.png` | **Bento command center** | A featured hero for Pharloom Map, tall cards for Hallownest Map and ASCII Studio, a horizontal File Browser card, an Add service tile and a live home-lab summary tile. |
| `03-editorial-cover-cards.png` | **Editorial cover cards** | Every tile is a full-bleed cover card (File Browser gets an illustrated folder cover). A readability scrim carries the title, description, status pills and action bar. |
| `04-editorial-cover-homelab.png` | **Editorial covers + Home lab** | The editorial cover grid with the Home lab summary card (4/4 online donut and stats) moved into the bottom-left rail, replacing the small "All systems online" note. |

- `00-overview.png` puts all three side by side with short notes.
- `current-dashboard.png` is the before-state captured from the running dashboard.
- Each `*.png` is a 2× capture of the matching `*.html` mockup at 1440×1000
  (the overview is 1800×610). The HTML files are static and self-contained apart
  from `assets/`; there is no network access.
- These are concept mockups only. Nothing under `internal/web` or `services.json` was changed.
