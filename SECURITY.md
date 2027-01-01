# Security

Storedit holds private photos, so reports about its security come first.

## Report a problem

Please do not open a public issue. Use **Report a vulnerability** under
[Security](https://github.com/wyatts97/storedit/security) on GitHub, which only the maintainer can read. Say what
someone could do with it, how to repeat it, and which version or commit you tried. Do not include photos or passwords of real people.

Storedit is made by one person in their spare time. You get an answer as soon as possible, and credit for what
you found if you want that. Please give time for a fix before you write about it.

## Which versions get fixes

Only the newest one.

## What counts

Anything that gives someone more than they should have, such as:

- seeing or changing files without an account, or beyond what a share link or an upload link allows
- opening the locked album or a private album of someone else through the app
- an ordinary account doing what only an admin may
- a photo or video that makes the server run something or read other files

## What is known

These are choices, and described in the [guide](docs/guide.md):

- **Whoever runs the server can read everything.** The locked album and private albums are kept apart by the app, and not encrypted.
- **Everyone with an account sees the whole library,** apart from locked and private albums.
- **Storedit speaks plain http.** Use it behind an https proxy when it can be reached from outside your network: see
  [Install](docs/install.md#open-it-from-another-computer).
