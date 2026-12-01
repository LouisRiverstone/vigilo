# Contributing to vigilo

Thanks for helping.

```
git clone https://github.com/<you>/vigilo.git && cd vigilo
git checkout -b feat/my-change

gofmt -l .                  # must print nothing
for m in . perago migro; do
  (cd $m && go vet ./... && go test -race -count=1 ./...)
done
```

The repository is three Go modules: the core at the root (it may depend on `robfig/cron/v3` only), and the `perago` and `migro` integrations. The core never imports perago or migro.

Optional: `pre-commit install` runs `gofmt` and `golangci-lint` before each commit.

1. For anything bigger than a small fix, open an issue first.
2. Branch from `main`; keep the PR to one concern.
3. Write tests that fail without your change. Use the fake clock pattern in `vigilo_test.go` rather than real sleeps.
4. Update the docs in `docs/` and `CHANGELOG.md` when user-visible behavior changes.
5. Use Conventional Commit messages (`feat:`, `fix:`, `test:`, `docs:`, `refactor:`, `chore:`).

Security problems: do not open a public issue; see [SECURITY.md](SECURITY.md).

By contributing you agree your work is released under the [MIT license](LICENSE).
