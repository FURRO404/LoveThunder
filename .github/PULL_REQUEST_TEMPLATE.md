**What and why**

**How it was tested**
- [ ] `go vet ./...` and `GOOS=windows go vet ./...`
- [ ] `go test -race ./...`
- [ ] tried in the panel with `-mock` (and `scripts/fake8111.py` if game events changed)

**Checklist**
- [ ] small and focused; tests added or updated
- [ ] safety limits (cap, time limit, STOP, localhost / CSRF checks) unchanged, or the change is explained
- [ ] no telemetry, no new network calls, no personal data in logs
- [ ] `vendor/` updated if `go.mod` changed
