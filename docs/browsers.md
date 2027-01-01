# Connect a browser

Settings has the download and the steps. Once the extension is installed, choose “Connect” on the page that opens, or in its window in the toolbar or menu. Your KeepTrack opens, and you choose “Allow” there. The download holds the address of your server, so the extension knows where to go. If you upload the file to Mozilla for signing, that address goes with it.

KeepTrack speaks the language of your browser. This page uses the English names of its buttons.

If a browser reaches KeepTrack under another address than the one you downloaded the extension from, create a connection code in Settings and paste it into the extension’s options. Then:

- **Save your open tabs:** click the KeepTrack button, then “Save open tabs…”. Check the list and choose “Save and close tabs”.
- **Save your place in videos:** choose “Allow all sites” once in the extension’s options. From then on, KeepTrack saves your place whenever you pause or leave, on every site, for titles in your library. Trailers and other videos are left out.
- **Let a site add titles:** open an episode there, click the button and turn on “Add new titles by itself”. New shows from that site then appear in your library once you watch them.
- **Turn it off:** untick “Follow my progress” in the same window for one site, or “Save my place on every site” in the extension’s options for all sites you didn’t choose yourself.
- **Allow single sites only:** instead of allowing all sites, open an episode and turn on “Follow my progress”. The browser asks for access to that site and its player. If the toolbar button later shows “!”, the player moved to an address KeepTrack may not see: choose “Allow it” there.
- **Correct a site that is read wrong:** in the same window, choose title, season or episode and click it on the page. KeepTrack remembers the spot for that site.

## Which browsers

| Browser | Extension |
| --- | --- |
| Vivaldi, Helium, Chrome, Edge, Brave (Chromium 121 or later) | Unpack the .zip to a place you keep, not among your downloads, and load the folder with the version in its name. It stays installed. |
| Floorp | Install the .xpi in `about:addons`. It stays installed. Tested in Floorp 12.14.2, with no setting changed. |
| Other Firefox relatives (128 or later) | Install the .xpi after setting `xpinstall.signatures.required` to `false`. Tested in Firefox Developer Edition. A browser that ignores this setting needs the signed file, as the regular Firefox does. |
| Firefox, and Firefox for Android (142 or later) | Only keeps extensions signed by Mozilla. Upload the .xpi at [addons.mozilla.org/developers](https://addons.mozilla.org/developers/) with your own free account, choose “On your own”, and install the signed file you get back. Settings has the steps. |
| Titanium on Android | Choose the .zip under “Install from file” in the options of its built-in extension. No signing needed. Not tested on a phone yet. |
| Ladybird 2026.51 or later (macOS, Linux) | In `about:settings#advanced` turn on "Allow unsigned extensions". Then in `about:extensions`, "Install from file…", pick the .xpi, tick "I trust this extension" and choose "Add". If the file is not listed, rename it to end in `.zip`. |
| Anything else, such as Chrome or Vanadium on Android | Use the “Save to KeepTrack” bookmark from Settings. It saves the page and episode, and the time if it can see the player, but can't follow a video. |

Every browser gets its own connection, and all browsers of a person share one library. A browser that lost its connection gets it back with “Connect”: choose it from the list on the page that opens. If several people use the same browser, it reports to the library it was connected to last.

## Update the extension

Install the new version with the same steps as for the first time. Chromium based browsers load it from its own new folder, Firefox and Floorp install it over the old one. The browser stays connected. Don't remove the old version first: browsers then delete its connection and settings.

Up to 1.9.2, Chromium based browsers took a new folder for a different extension, which had to be connected again. Since 2.0.0 it is the same extension in every folder. The step to 2.0.0 itself is the last one that needs a new connection in those browsers:

1. Update the server and leave each browser open for a minute, so that the server learns the code it uses.
2. Load the new extension. It appears next to the old one.
3. Choose “Connect” in the new extension, and then the name of that browser on the page that opens.
4. In the new extension's options, choose “Allow all sites” again, or allow your sites one by one. Turn off again what you had turned off, and turn “Add new titles by itself” on again where you used it.
5. Remove the old extension.

Don't unpack a new version over the folder of an older one. If a version before 2.0 was loaded from that folder, Chromium keeps a record of it that stops the new one from starting with the browser.

If KeepTrack is gone or asks for a code again whenever the browser starts, remove every KeepTrack on `chrome://extensions`, unpack the download to a new place, load that folder and choose “Connect”.

## On a phone

On Android, Chrome can install KeepTrack as an app when it is served over HTTPS. It then appears in the share menu, so you can share a page or video to it. On GrapheneOS that is reported not to work; there, use Titanium with the extension.

The installed app shows the same library and the same “Resume at 12:34” buttons, but it can't contain the extension. What a resume link does depends on the browser that opens it:

- **YouTube, Twitch, Vimeo and Netflix:** the link carries the site's own start time, so no extension is needed.
- **Other sites, in a browser with the extension:** the video jumps to the saved second if KeepTrack may see the site and its player there.
- **Other sites, without the extension:** the page opens, but the video doesn't jump. Choose the “Save to KeepTrack” bookmark once on that page to jump, if it can see the player. Otherwise go to the time shown on the button yourself.

Without the extension, nothing you watch on the phone is saved by itself. Share the page to KeepTrack to save it, or use the bookmark, which also saves the time if it can see the player.
