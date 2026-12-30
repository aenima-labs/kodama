# Contributing to Kodama

Bug reports, questions and pull requests are welcome. Kodama is a small team's working prototype, so please open an issue before a large change. That way we can agree on the direction before you spend time on it.

## Report a bug or suggest a change

Open an [issue](https://github.com/aenima-labs/kodama/issues). For a security problem, follow [SECURITY.md](SECURITY.md) and do not open an issue.

Kodama is about people's lives. Do not put a real person's recordings, transcripts or memories in an issue, a test or a pull request. The people in this repository are invented; use one of them.

## Set up

You can work on one part without running the rest:

| Part | What you need | Guide |
|---|---|---|
| Go backend and memory engine | Go, a C compiler, libopus | [`backend/`](backend/README.md) |
| Flutter apps | Flutter 3.44.9, `uv` | [`apps/listener/`](apps/listener/README.md), [`apps/donor/`](apps/donor/README.md), [`packages/`](packages/README.md) |
| Operator web app | Node 24, pnpm | [`platform/`](platform/README.md) |
| Evals | `uv` | [`evals/`](evals/README.md) |
| Everything together | Docker, Ollama and provider keys | [Laptop stack](docs/23-operations.md#laptop-stack) |

Install the git hooks once per clone. They run the quick checks on what you commit:

```bash
uv run inv dev.setup
```

## Make a change

1. Branch from `main`.
2. Add a test that fails without your change, when the change can be tested.
3. Update the document in [`docs/`](docs/) that describes what you changed. Docs say how things work now; plans and open questions go in issues.
4. Open a pull request that says what changed and why, with `Closes #N` for its issue.

CI runs the tests and checks for the parts you touched, and all of them must pass.

Do not commit compiled programs, archives, databases, model weights or any file over 1 MB. CI checks every commit, because Git keeps a file even after it is deleted.

## License

Your contribution is licensed under the [Apache License 2.0](LICENSE), like the rest of the repository.
