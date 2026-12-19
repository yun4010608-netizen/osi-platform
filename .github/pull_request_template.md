## What and why

## How it was verified

<!-- tests run, manual checks; for runtime changes, what happens during a rolling update -->

## Checklist

- [ ] Works while another instance is restarting (rolling update): in-flight Runs, locks and data stay consistent
- [ ] Idempotent: running it twice has the same effect as once
- [ ] Schema changes are backward compatible with the previous version (docs/database-migrations.md)
- [ ] No secrets in the diff
