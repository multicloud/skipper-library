# n8n (agent guide)

One n8n instance with state in an external PostgreSQL.

## Rules

- n8n costs 4 slices. It needs a paid subscription. Tell the user before you deploy.
- Read the license section in README.md. Do not deploy n8n as a service for other people.
- Ask the user to run `skipper secret set <NAME>` for `DB_POSTGRESDB_HOST`, `DB_POSTGRESDB_USER`, `DB_POSTGRESDB_PASSWORD`, `N8N_ENCRYPTION_KEY`, `N8N_INSTANCE_OWNER_EMAIL` and `N8N_INSTANCE_OWNER_PASSWORD_HASH`. README.md shows how the user makes the hash. If the database certificate is signed by a private authority (Supabase is one), the user also stores it: `skipper secret set DB_POSTGRESDB_SSL_CA < <certificate file>`. README.md has a full Supabase example. If the organization has its own pool, add `--pool <pool>` to each `skipper secret set` until the first release. The user types each value. Never type, print, log or commit a value.
- After the first deploy, ask the user to run `skipper secret set N8N_WEBHOOK_URL` with the value `https://<n8n-host>/`. Then deploy again. Without this secret, webhook URLs do not use the public address.
- Never change `N8N_ENCRYPTION_KEY` on a live instance: stored credentials become unreadable.
- Do not add a database service or a volume to `compose.yaml`.
- On the shared hosted pool, ask the user where the database is. Then set `x-skipper.location` to a location near it.
- Do not add `cpus:` and do not raise `mem_limit`. Either change needs more slices.
- Check with `./smoke.sh https://<n8n-host>`.

## CLAUDE.md snippet

```markdown
## n8n
- n8n at https://<n8n-host>, deployed with Skipper (4 slices, state in external PostgreSQL).
- Secrets are set by the user with `skipper secret set`. Never type or print them.
```
