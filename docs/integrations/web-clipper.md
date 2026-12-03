# Web Clipper

The Seshat Web Clipper is a browser extension that saves the page or selection
you are reading as a memo, with a link back to the source. It speaks the same
API as the app, so it works with any Seshat instance.

## Install

- [Chrome Web Store](https://chromewebstore.google.com/detail/memos-web-clipper/nebaoebnljalfegiidibihhkebeiklbl)
- [Firefox Add-ons](https://addons.mozilla.org/en-US/firefox/addon/memos-web-clipper/)

The extension is maintained upstream as
[`usememos/web-clipper`](https://github.com/usememos/web-clipper); this page is
the setup guide for a Seshat instance.

## Connect it

1. In Seshat, open **Settings → Access tokens → Create**.
2. Give the token a clear name such as `web clipper`, choose an expiry, and
   leave the memory scopes empty. The clipper only needs ordinary memo access.
3. Copy the token when it is shown; it is not shown again.
4. Open the extension's options, set the server URL to your instance
   (`https://notes.example.com`, no trailing slash and no `/api`), and paste the
   token.
5. Save and clip a page to confirm the memo appears in your timeline.

If the instance is self-hosted, the browser must be able to reach it directly.
A server on `localhost` works only in the browser profile on that machine.

## What it saves

- The page title and URL as a Markdown link.
- The selected text, the full page, or a bookmark, depending on the action you
  choose.
- Images from the page when the extension offers them.

Clipped memos are ordinary memos: tag them, edit them, or include them in
memory like anything else. Revoke the token in **Settings → Access tokens** if
you stop using the extension.
