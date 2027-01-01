# Helping with Storedit

Bug reports, ideas, corrections to the docs and code are all welcome. Storedit is made by one person in their spare time,
so an answer can take a while.

## Report a bug or suggest something

[Open an issue](https://github.com/wyatts97/storedit/issues/new/choose) and pick the form that fits. Look through the
[open ones](https://github.com/wyatts97/storedit/issues) first.

- **Is it about security?** Then do not open an issue: [SECURITY.md](SECURITY.md) says how to report it privately.
- **Keep your own things out of it.** Issues are public. Check screenshots and logs for faces, file names, addresses, share
  links and the link that creates the first account.

Trying Storedit on an NVIDIA card is a real help: nobody has yet. Tell what **Settings > Converting** shows, working or not.

## Change the code

For anything larger than a small fix, open an issue first, so that you do not spend an evening on something that does not fit.

Storedit tries to stay small, and these are on purpose:

- One container with one program in it. No separate database or other services.
- Next to nothing happens while nobody uses it. Heavy work starts when someone asks for it or turns it on.
- An original is never changed by an edit, and nobody sees someone else's locked or private files.
- It works on AMD, Intel and NVIDIA cards, and without any.
- https is left to your own proxy.

[Working on Storedit](docs/development.md) shows where everything is. Then:

1. Fork the repository and make a branch.
2. Make the change, with a test where one makes sense. Run `gofmt` on Go files, and write comments as short, plain sentences.
3. Run the tests and the build:

   ```
   go vet ./... && go test ./...
   cd web && npm ci && npm test && npm run build
   ```

4. Change the [guide](docs/guide.md) if people will notice, and add a line under "Not released yet" in the
   [changelog](CHANGELOG.md).
5. Open a pull request that says what changes and how you checked it. Add a picture if it changes how something looks, on a
   computer and on a phone.

Use a copy of some photos while you work, never your only ones.

## Licence

Storedit is under the [AGPL-3.0](LICENSE), and what you contribute is too. Only add code, fonts, icons or pictures that may
be shared under it, and say where they come from.

Be kind to each other. Comments that are not get removed.
