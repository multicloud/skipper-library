# n8n (4 slices)

[n8n](https://github.com/n8n-io/n8n) `3.5.6` for your own use, with state in your external PostgreSQL.

> **4 slices require a paid subscription (only 1 slice is free).**

> **The owner account comes from your secrets.** The URL is public, so the start fails without them. No visitor can claim a new instance.

Status: tested with local containers (arm64), in CI (amd64) and once on a hosted Skipper pool with Supabase.

## License

n8n uses the [Sustainable Use License](https://github.com/n8n-io/n8n/blob/master/LICENSE.md). It is not an open source license. You may run your own instance. You may not host n8n as a service in which your clients build workflows. See the [n8n license FAQ](https://docs.n8n.io/n8n-community-license). The Apache-2.0 license of this repository covers these files only, not n8n.

## Deploy

1. Create an empty PostgreSQL database named `n8n` that your pool can reach. The connection uses TLS on port 5432. [Example with Supabase](#example-supabase-step-by-step).
2. Store the secrets. Each command asks for the value. If your organization has its own pool, add `--pool <pool>` to each command until the first release:

   ```bash
   skipper secret set DB_POSTGRESDB_HOST
   skipper secret set DB_POSTGRESDB_USER
   skipper secret set DB_POSTGRESDB_PASSWORD
   skipper secret set N8N_ENCRYPTION_KEY
   skipper secret set N8N_INSTANCE_OWNER_EMAIL
   skipper secret set N8N_INSTANCE_OWNER_PASSWORD_HASH
   ```

   Make the encryption key with `openssl rand -hex 32`. The last value is a bcrypt hash, not the password. This command asks for the password and prints the hash:

   ```bash
   htpasswd -nBC 10 "" | tr -d ':\n' | sed 's/^\$2y/$2a/'
   ```

   Keep a copy of `N8N_ENCRYPTION_KEY`. Without it, stored credentials are lost.
3. Deploy: `skipper up --pool <pool>`
4. Open the URL and sign in with your email and password.
5. Store the URL for webhooks (`https://<n8n-host>/`), then deploy again:

   ```bash
   skipper secret set N8N_WEBHOOK_URL
   skipper up --pool <pool>
   ```

6. Check: `./smoke.sh https://<n8n-host>`

n8n applies the owner email and hash on each start. You cannot change them in the n8n user interface. To change the password, store a new hash and deploy again.

For another database name or port, change `compose.yaml`. If your database certificate is signed by a private authority, store its certificate as `DB_POSTGRESDB_SSL_CA`.

## Example: Supabase, step by step

This walkthrough uses a [Supabase](https://supabase.com) project as the database. A Free project is enough to try n8n.

### Before you start

- A Multicloud organization that you own, with a paid subscription (n8n needs 4 slices).
- The Skipper CLI: `uv tool install multicloud-cli` (or `pipx install multicloud-cli`), then `mctl auth login`.
- `psql`, `openssl` and `htpasswd`. On macOS: `brew install libpq`, then `export PATH="$(brew --prefix libpq)/bin:$PATH"`.
- This folder: `git clone https://github.com/multicloud/skipper-library && cd skipper-library/blueprints/n8n`

Run every command below in this folder, in the same terminal. `compose.yaml` gives the app its name, `n8n`.

```bash
export MULTICLOUD_ORG=<org-id>
```

### 1. Create the Supabase project

1. Open the [Supabase dashboard](https://supabase.com/dashboard) and create a project, for example `n8n`.
2. Choose a region near your pool. On the shared hosted pool, do it the other way: choose the database region first, then set `x-skipper.location` in `compose.yaml` to a [location](https://multicloud.io/docs/region-groups) near it.
3. Set a database password and save it in your password manager.

n8n does not use the Supabase Data API. You can turn it off.

### 2. Copy the connection string and the certificate

1. In the project, click **Connect**, then **Direct**, then **Session pooler**. Copy the connection string as it is.
2. Open **Database settings**, section **SSL Configuration**, and download the certificate (`prod-ca-2021.crt`) to your `Downloads` folder.

Run the next command, paste the connection string and press Enter. The input stays hidden.

```bash
read -r -s DB_URL
```

Run the next command, type your database password and press Enter:

```bash
read -r -s PGPASSWORD
```

Then take the user and the host from the string:

```bash
export PGPASSWORD; rest=${DB_URL#*://}; export DB_USER=${rest%%:*}; rest=${rest##*@}; export DB_HOST=${rest%%:*}
```

Use the session pooler. The direct host (`db.<project-ref>.supabase.co`) has only an IPv6 address on a Free project. The transaction pooler (port 6543) is not for n8n.

### 3. Create the database

```bash
export PGSSLMODE=verify-full PGSSLROOTCERT="$HOME/Downloads/prod-ca-2021.crt"
psql "host=$DB_HOST port=5432 user=$DB_USER dbname=postgres" -c 'create database n8n'
psql "host=$DB_HOST port=5432 user=$DB_USER dbname=n8n" -c 'select current_database()'
```

The second command must print `n8n`.

### 4. Store the secrets

No secret goes on a command line. `--pool` is needed only before the first release. If your organization has no pool of its own, you can leave it out, and the app goes to a hosted pool.

```bash
printf '%s' "$DB_HOST" | skipper secret set DB_POSTGRESDB_HOST --pool <pool>
printf '%s' "$DB_USER" | skipper secret set DB_POSTGRESDB_USER --pool <pool>
printf '%s' "$PGPASSWORD" | skipper secret set DB_POSTGRESDB_PASSWORD --pool <pool>
skipper secret set DB_POSTGRESDB_SSL_CA --pool <pool> < "$PGSSLROOTCERT"
unset DB_URL PGPASSWORD
```

The encryption key protects the credentials that you save in n8n. Make it once, keep the file in a safe place, and never change it:

```bash
[ -s "$HOME/n8n-encryption-key" ] || (umask 077 && openssl rand -hex 32 > "$HOME/n8n-encryption-key")
skipper secret set N8N_ENCRYPTION_KEY --pool <pool> < "$HOME/n8n-encryption-key"
```

Your n8n sign-in. You do not need an account at n8n.io. These values create the owner of your own n8n: choose any email address of yours and a new password. The first command asks for your email. The second command asks for a new password twice and stores only its bcrypt hash:

```bash
skipper secret set N8N_INSTANCE_OWNER_EMAIL --pool <pool>
htpasswd -nBC 10 "" | tr -d ':\n' | sed 's/^\$2y/$2a/' | skipper secret set N8N_INSTANCE_OWNER_PASSWORD_HASH --pool <pool>
```

Check the names (there must be seven):

```bash
skipper secret list
```

### 5. Deploy

```bash
skipper up --pool <pool>
skipper logs --tail 100
```

`skipper up` waits and prints the URL. The first URL can take some minutes (DNS record and certificate). On the first start, n8n creates its tables. This can take more than 20 minutes. n8n is not ready until it ends.

Wait until n8n is ready. Do not continue to step 6 before this command prints `ALL PASS`:

```bash
WAIT_SECONDS=2400 ./smoke.sh https://<n8n-host>
```

The log must show no database error and no certificate error.

### 6. Set the webhook URL

```bash
printf '%s' 'https://<n8n-host>/' | skipper secret set N8N_WEBHOOK_URL
skipper up
```

### 7. Check and sign in

```bash
./smoke.sh https://<n8n-host>
```

Open `https://<n8n-host>` and sign in with your email and password.

### Supabase Free plan

Supabase pauses a Free project after a period of low activity, and n8n then loses its database. Resume the project in the Supabase dashboard. The [Supabase documentation](https://supabase.com/docs/guides/platform/free-project-pausing) has the current limits.

### Remove everything

```bash
skipper down
```

`skipper down` stops the app. Then delete the Supabase project (**Project settings**, **General**, **Delete project**). The deletion removes the data and cannot be undone. Delete `$HOME/n8n-encryption-key` if you do not need it.

## Size

`mem_limit: 1g` and no `cpus` give 4 slices. n8n did not run in less than 3 slices in our tests. 4 slices leave room for workflow data. Heavy workflows can need more memory.

## Tests that we ran

Date: 2026-12-14. Image `n8nio/n8n:3.5.6@sha256:9a233a6b05e1265c17b6969e4e8514529981cb2b9711c8b8e3d5be2b6b44eb03`. Host: OrbStack, arm64, cgroup v2, Docker 29.8.2. Swap off.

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

### On a hosted Skipper pool with Supabase

This compose file, unchanged, on a hosted pool (gVisor), with a Supabase Free database in `us-east-1` through the session pooler with TLS verification. The app address was in AWS Hyderabad, India.

- `create database n8n` worked, and n8n used that database.
- The first start took more than 20 minutes to create the tables. We deployed a second time during that time. `/healthz/readiness` returned 503 until the end. We did not measure why it was slow.
- Then `smoke.sh` passed, and the owner account existed.

## Good to know

- CPU: 4 slices give 100 cpu-units. Our tests had 1.25 CPUs or no limit, so CPU-heavy workflows can be slower. Raise the slice count if you need more.
- During a release, the old and the new pod can run together for a short time. A scheduled workflow can then run twice.
- Files that n8n writes to its disk are lost on each release. This includes community nodes and binary data in the filesystem mode.
- Found a problem? [Open an issue](https://github.com/multicloud/skipper-library/issues).

## Local run (no Skipper)

```bash
docker compose -f compose.yaml -f compose.local.yaml up
./smoke.sh http://localhost:5678
```

`compose.local.yaml` is for local use only. It adds a throwaway PostgreSQL and test values.
