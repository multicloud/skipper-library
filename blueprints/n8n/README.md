# n8n (4 slices)

[n8n](https://github.com/n8n-io/n8n) `3.5.6` for your own use, with state in your external PostgreSQL.

> **4 slices require a paid subscription (only 1 slice is free).**

> **The owner account comes from your secrets.** The URL is public, so the start fails without them. No visitor can claim a new instance.

Status: tested with local containers only. UNVERIFIED on a Skipper pool: not run there.

## License

n8n uses the [Sustainable Use License](https://github.com/n8n-io/n8n/blob/master/LICENSE.md). It is not an open source license. You may run your own instance. You may not host n8n as a service in which your clients build workflows. See the [n8n license FAQ](https://docs.n8n.io/n8n-community-license). The Apache-2.0 license of this repository covers these files only, not n8n.

## Deploy

1. Create an empty PostgreSQL database named `n8n` that your pool can reach. The connection uses TLS on port 5432.
2. Store the secrets. Each command asks for the value:

   ```bash
   skipper secret set DB_POSTGRESDB_HOST
   skipper secret set DB_POSTGRESDB_USER
   skipper secret set DB_POSTGRESDB_PASSWORD
   skipper secret set N8N_ENCRYPTION_KEY   # make one with: openssl rand -hex 32
   skipper secret set N8N_INSTANCE_OWNER_EMAIL
   skipper secret set N8N_INSTANCE_OWNER_PASSWORD_HASH
   ```

   The last value is a bcrypt hash, not the password. This command asks for the password and prints the hash:

   ```bash
   htpasswd -nBC 10 "" | tr -d ':\n' | sed 's/^\$2y/$2a/'
   ```

   Keep a copy of `N8N_ENCRYPTION_KEY`. Without it, stored credentials are lost.
3. Deploy: `skipper up --pool <pool>`
4. Open the URL and sign in with your email and password.
5. Store the URL for webhooks, then deploy again:

   ```bash
   skipper secret set N8N_WEBHOOK_URL      # https://<n8n-host>/
   skipper up --pool <pool>
   ```

6. Check: `./smoke.sh https://<n8n-host>`

n8n applies the owner email and hash on each start. You cannot change them in the n8n user interface. To change the password, store a new hash and deploy again.

For another database name or port, change `compose.yaml`. If your database certificate is signed by a private authority, store its certificate as `DB_POSTGRESDB_SSL_CA`.

## Size

`mem_limit: 1g` and no `cpus` give 4 slices. n8n did not run in less than 3 slices in our tests. 4 slices leave room for workflow data. Heavy workflows can need more memory.

## Tests that we ran

Date: 2026-12-14. Image `n8nio/n8n:3.5.6@sha256:9a233a6b05e1265c17b6969e4e8514529981cb2b9711c8b8e3d5be2b6b44eb03`. Host: OrbStack, arm64, cgroup v2, Docker 29.8.2. Swap off. No gVisor.

### Memory sizes (SQLite, 1.25 CPU limit)

| Limit | Slices | First start (empty database) | Second start (with 2 workflows) |
|---|---|---|---|
| 256 MiB | 1 | Killed, out of memory (exit 137) | not run |
| 384 MiB | 2 | Killed, out of memory (exit 137) | not run |
| 512 MiB | 2 | Crashed, JavaScript heap out of memory (exit 134) | Crashed (exit 134) |
| 768 MiB | 3 | Ran, health 200, peak at the limit | Ran, peak at the limit |
| 1 GiB | 4 | Ran, ready in about 11 s, peak about 772 MiB | Ran, peak 824 MiB |

At 256 MiB, `--max-old-space-size=160` did not help. At 512 MiB, `--max-old-space-size=384` did not help (exit 137).

On the second start at 768 MiB and 1 GiB we called two webhook workflows, a `Set` node and a `Code` node that builds 5,000 rows of 200 characters. Each got 1 request and then 50 requests, 10 in parallel. All returned 200.

### This compose file with PostgreSQL (1 GiB, no CPU limit)

`compose.yaml` with `compose.local.yaml` (PostgreSQL 16, no TLS):

- `smoke.sh` passed. The owner account existed after the first start.
- Sign-in with the right password returned 200, and with a wrong password 401. The public owner setup call returned 400.
- The same two webhook workflows: 1 request and then 50 requests, 10 in parallel. All returned 200.
- Peak memory: 687 MiB on the first start, 666 MiB on the second start with the requests. No out-of-memory events, no restarts.
- With a missing secret the container exits with status 1 and names the secret.
- The static Skipper compose check reports 0 stops and 0 notices. The slice count is 4. A hosted deploy also shows a notice for the image size.

### On amd64 (CI)

The `blueprints (ubuntu-24.04)` job starts this compose file with PostgreSQL and runs `smoke.sh`. It passed on [pull request 10](https://github.com/multicloud/skipper-library/pull/10). CI does not check memory.

### Not verified

Each item in this list is `UNVERIFIED`.

- Any run on a Skipper pool, and any run under gVisor.
- CPU: the tests had 1.25 CPUs or no limit. 4 slices give 100 cpu-units, which is much less than 1.25 CPUs.
- The live updates of the editor (WebSocket) through the Skipper proxy.
- An external PostgreSQL over TLS.
- Webhook URLs behind the Skipper proxy, and `N8N_PROXY_HOPS=1`.
- During a release, the old and the new pod can run together for a short time. A scheduled workflow can then run twice.
- Long-running load and large binary data.

Files that n8n writes to its disk are lost on each release. This includes community nodes and binary data in the filesystem mode.

## Local run (no Skipper)

```bash
docker compose -f compose.yaml -f compose.local.yaml up
./smoke.sh http://localhost:5678
```

`compose.local.yaml` is for local use only. It adds a throwaway PostgreSQL and test values.
