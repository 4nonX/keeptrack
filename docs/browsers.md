# Connect a browser

Settings has the download, the steps and the connection code. The quickest way to connect: create the code in the browser you want to connect, leave that page open, open KeepTrack from the toolbar or the browser’s menu and choose “Connect”. Then:

- **Save your open tabs:** click the KeepTrack button, then “Save open tabs…”. Check the list and choose “Save and close tabs”.
- **Follow a site:** open an episode there, click the button and turn on “Follow my progress”. The browser asks for access to that site.
- **Correct a site that is read wrong:** in the same window, choose title, season or episode and click it on the page. KeepTrack remembers the spot for that site.

## Which browsers

| Browser | Extension |
| --- | --- |
| Vivaldi, Helium, Chrome, Edge, Brave (Chromium 121 or later) | Load the unpacked .zip folder. It stays installed. |
| Floorp | Install the .xpi in `about:addons`. It stays installed. Tested in Floorp 12.14.2, with no setting changed. |
| Other Firefox relatives (128 or later) | Install the .xpi after setting `xpinstall.signatures.required` to `false`. Tested in Firefox Developer Edition. A browser that ignores this setting needs the signed file, as the regular Firefox does. |
| Firefox, and Firefox for Android (142 or later) | Only keeps extensions signed by Mozilla. Upload the .xpi at [addons.mozilla.org/developers](https://addons.mozilla.org/developers/) with your own free account, choose “On your own”, and install the signed file you get back. Settings has the steps. |
| Titanium on Android | Choose the .zip under “Install from file” in the options of its built-in extension. No signing needed. Not tested on a phone yet. |
| Ladybird 2026.51 or later (macOS, Linux) | In `about:settings#advanced` turn on "Allow unsigned extensions". Then in `about:extensions`, "Install from file…", pick the .xpi, tick "I trust this extension" and choose "Add". If the file is not listed, rename it to end in `.zip`. |
| Anything else, such as Chrome or Vanadium on Android | Use the “Save to KeepTrack” bookmark from Settings. It saves the page and episode, but can't follow a video. |

Every browser gets its own connection code, and all of them share one library.

On Android, Chrome can install KeepTrack as an app when it is served over HTTPS. It then appears in the share menu, so you can share a page or video to it. On GrapheneOS that is reported not to work; there, use Titanium with the extension.
