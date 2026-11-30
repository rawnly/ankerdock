Anker Hub is unofficial: it is not made by, endorsed by, or supported by Anker.

Its code is under the MIT license (see LICENSE). Two things it carries come
from Anker's own software:

- `assets/crop-frame.png` is the vignette Anker Dock Manager Web draws over
  every screensaver picture so it fades into the hub's bezel. It is Anker's
  asset, kept here so the hub shows a picture the way Anker's app does. It is
  not covered by the MIT license; replace it if you redistribute this app.
- `PROTOCOL.md` describes the hub's serial protocol, recovered by reading the
  JavaScript of Anker Dock Manager Web and the Electron app Anker Dock
  Manager for Mac. It is documentation of observed behaviour, written by this
  project; no Anker code is included.

"Anker", "AnkerWork" and "Anker Dock Manager" are trademarks of Anker
Innovations. They are used here only to describe what this app talks to.

The hub's factory reset erases the settings and the screensaver pictures on
the device. Firmware updates and the VALORANT theme skins are deliberately
not implemented: they rewrite the hub's memory, so this app leaves them to
Anker's software.
