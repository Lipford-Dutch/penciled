# penciled

Self-hosted scheduling and booking in one binary, built first for service
businesses. Share a link, a customer picks an arrival window for a visit to
their address, and the job lands on your calendar with travel time around it.
It does plain meeting links too. An open-source alternative to Calendly for one
person or a small shop, with no account at anyone else's service.

**Status:** scaffold only; only `penciled version` works so far. The build plan
is [docs/PLAN.md](docs/PLAN.md).

## Build and run

Needs Go 1.27 and no C compiler: `CGO_ENABLED=0 go build -o penciled ./cmd/penciled`
builds the binary, `./penciled help` lists the commands, and
`bash scripts/accept.sh` runs the tests and the acceptance.

## License

MIT
