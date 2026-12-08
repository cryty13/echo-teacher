# Contributing to echo-teacher

Thanks for wanting to help. Issues and pull requests are welcome in English or
Portuguese.

## Setting up

You need Go (the version in `go.mod`), a C compiler, [Ollama](https://ollama.com)
and, for the Postgres store, Docker.

```sh
make instalar
make iniciar
```

`make instalar` currently assumes macOS with Homebrew. On Linux, install Go,
gcc and Ollama yourself, then run `ollama pull llama3.1:8b`,
`ollama pull nomic-embed-text` and `go run ./cmd/professor modelos`.

## How changes get in

`main` is protected: nothing is pushed to it directly, not even by the
maintainer. Every change goes through a pull request and CI must be green.

1. Create a branch from an up-to-date `main`:

   ```sh
   git switch main
   git pull
   git switch -c feat/short-description
   ```

   Prefixes: `feat/`, `fix/`, `docs/`, `refactor/`, `test/`, `ci/`, `chore/`.

2. Commit using [Conventional Commits](https://www.conventionalcommits.org):
   `feat(tutor): ...`, `fix(ws): ...`, `docs: ...`. Keep each commit to one idea.

3. Before pushing:

   ```sh
   make fmt
   make test
   ```

   `make test` runs `go vet` and the tests that need no models. If you touched
   speech or storage code, also run `make test-voz` or `make test-banco`.

4. Push and open a pull request against `main`. Fill in the template: what,
   why and how to test.

5. A maintainer reviews, CI runs, and the PR is merged. Delete the branch
   afterwards.

## What not to commit

- Speech models (`modelos/`), study materials (`materiais/`), local data
  (`dados/`) and `.env`. They are in `.gitignore`; keep them there.
- Copyrighted course material, even as a test fixture. Write a small text of
  your own instead.

## Code style

- `gofmt` formatting; `go vet` and `golangci-lint` clean.
- New code and identifiers in English. What the student sees and hears stays
  in Portuguese and English, as the lesson requires.
- Every exported name has a doc comment.
- Behaviour changes come with a test. Tests that need models or a database
  must skip when the environment variable they depend on is missing.

## Licensing

By contributing you agree that your work is licensed under the
[Apache License 2.0](LICENSE). See [NOTICE](NOTICE) for third-party components.
