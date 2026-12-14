# Contributing

Thanks for adding to the library. Every entry is one `compose.yaml` that deploys as one Skipper app, so the rules below keep each entry deployable by anyone.

## Add an entry

1. Pick a shelf: `demos/` (our app that shows a Skipper feature), `starters/` (a project template) or `blueprints/` (a compose file for an image made by others).
2. Copy the closest existing entry and rename the folder. Use a short, lowercase, hyphenated name.
3. Meet every rule in [docs/ENTRY-SPEC.md](docs/ENTRY-SPEC.md).
4. Run `python3 tools/gen_catalog.py` to rebuild `catalog.json` and the index in the README.
5. Open a pull request. CI builds both platforms and runs your `smoke.sh`.

## Rules in short

- One public service, one HTTP port.
- Public, multi-arch (amd64 and arm64) image with a numeric, non-zero `USER`.
- No database image, no named volume, no `build:`-only service.
- The first deploy needs no secret, unless the entry says otherwise at the top of its README.
- No real secret in the repository. A test value goes only in a local-only override file.
- Say how you tested it, and list known limits. You do not need to list everything you did not test.

## Commit and review

Small pull requests, one entry or one fix each. A maintainer must approve before merge. Images are published by a maintainer through the `publish` workflow, never from a pull request.

## Security

Report a vulnerability as described in [SECURITY.md](SECURITY.md). Do not open a public issue for it.
