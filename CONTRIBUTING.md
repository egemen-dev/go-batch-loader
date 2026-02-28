# Contributing

Contributions are welcome! Please follow these guidelines:

## Getting Started

```bash
git clone https://github.com/egemen-dev/go-batch-loader
cd go-batch-loader
go mod download
go test -race ./...
```

## Guidelines

- Keep the API surface small and focused
- No external dependencies beyond `golang.org/x/sync`
- All new functionality must include tests
- Run `go test -race ./...` before submitting — race detector must pass
- Run `go vet ./...` — no vet warnings
- Follow standard Go formatting (`gofmt`)

## Submitting Changes

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/my-feature`)
3. Write tests for your changes
4. Ensure all tests pass with race detector
5. Open a pull request with a clear description of the problem and solution

## Reporting Issues

Open an issue on GitHub with:
- Go version (`go version`)
- A minimal reproduction case
- Expected vs actual behavior
