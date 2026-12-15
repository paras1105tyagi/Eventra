# Deploying Eventra on an Oracle Always Free VM

One Linux server runs the whole system with Docker Compose. Caddy is the only service open to the internet; it handles HTTPS, serves the website and forwards `/api` and `/grafana`.

```text
internet ──443──▶ Caddy ──▶ website files
                    ├─────▶ api ──────▶ Postgres, Redis
                    └─────▶ grafana ──▶ Prometheus
                          worker ─────▶ Postgres, RabbitMQ, Mailpit, customer webhooks
```

## 1. Before you start: avoid charges

- [ ] Stay on the Free Tier account. Never click "Upgrade to Pay As You Go". Oracle states the card is not charged unless the account is upgraded.
- [ ] Create only resources marked **Always Free-eligible**, in your home region.
- [ ] Create a $1 monthly budget with an alert at 1%. It only sends an email; it does not stop spending.
- [ ] After sign-up, turn off international and online payments for the card in your bank's app.
- [ ] Turn on two-step login for the Oracle account.
- [ ] After setup, check that Cost Analysis shows 0.

Oracle can reclaim a free VM that is idle for 7 days: CPU, network and memory use all below 20%. Demo traffic is too light to prevent this. A small VM helps, because the stack then uses a larger share of its memory, but it is not a guarantee. Keep a database backup outside the server (section 7).

## 2. Create the VM

| Setting | Value |
|---|---|
| Image | Canonical Ubuntu 24.04 (aarch64) |
| Shape | `VM.Standard.A1.Flex`, 2 OCPU, 4 GB memory |
| Network | New VCN with a public subnet, public IPv4 address assigned |
| SSH keys | Generate a key pair and download the private key |
| Boot volume | Default size |

Check that the shape shows "Always Free-eligible" before creating it. If Oracle reports "out of capacity", try another availability domain or try again later.

In the subnet's security list, add two ingress rules: source `0.0.0.0/0`, protocol TCP, destination ports `80` and `443`. Port 22 is already open.

## 3. Connect and install Docker

On your laptop:

```bash
chmod 600 ~/Downloads/<key-file>.key
ssh -i ~/Downloads/<key-file>.key ubuntu@<vm-ip>
```

On the VM:

```bash
sudo apt update && sudo apt install -y make git
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker ubuntu
exit
```

Connect again so the group change applies, then check with `docker run --rm hello-world`.

## 4. Point a domain at the VM

HTTPS needs a name. Create a free subdomain at [duckdns.org](https://www.duckdns.org) and set its IP to the VM's public IP. Check it from your laptop with `getent hosts your-name.duckdns.org`.

## 5. Start Eventra

On the VM:

```bash
git clone https://github.com/paras1105tyagi/Eventra.git
cd Eventra
make prod-env DOMAIN=your-name.duckdns.org
make prod-up
```

`make prod-env` writes `.env.prod` with random passwords, readable only by you. It is gitignored; never commit or share it. It also sets lower limits than local development, because anyone can sign up: 2 events per second per company, and events are kept for 3 days, so the 7-day charts only show the last 3. `make prod-up` builds the images, applies migrations, starts everything and waits until it is healthy.

Open `https://your-name.duckdns.org`. The first visit can take a minute while Caddy gets the certificate.

If the site does not open:

1. `make prod-ps`: every service should be up; `migrate` should be `Exited (0)`.
2. `make prod-logs s=caddy`: certificate errors usually mean the domain or port 80 is wrong.
3. `curl -I http://localhost` on the VM: if this works but the internet does not, check the security list. Oracle's Ubuntu images also have their own firewall; open it with:

```bash
sudo iptables -I INPUT -p tcp -m multiport --dports 80,443 -j ACCEPT
sudo netfilter-persistent save
```

## 6. Log in

| Login | Password |
|---|---|
| `demo@eventra.dev` and the other demo companies | `demo-password-123` (public, safe to share) |
| `admin@eventra.dev` (sees every company) | private: `grep SEED_ADMIN_PASSWORD .env.prod` |

Anyone can use the demo logins, so a visitor may change the demo data. `docker restart eventra-prod-seed-1` recreates missing demo workflows and API keys.

`https://your-name.duckdns.org/grafana/` is public and read-only. It shows totals only, never company names or payloads. To edit it, log in as `admin` with `GRAFANA_ADMIN_PASSWORD`.

The other tools are private. Open an SSH tunnel from your laptop, stop your local stack first if it uses the same ports, and browse to `localhost`:

```bash
ssh -i <key-file>.key -L 8025:localhost:8025 -L 8081:localhost:8081 -L 15672:localhost:15672 -L 9091:localhost:9091 ubuntu@<vm-ip>
```

| Tool | URL through the tunnel |
|---|---|
| Mailpit (emails sent by workflows) | http://localhost:8025 |
| Adminer (database) | http://localhost:8081 |
| RabbitMQ | http://localhost:15672 |
| Prometheus | http://localhost:9091 |

## 7. Day-to-day commands

| Task | Command on the VM |
|---|---|
| Update to the latest code | `git pull && make prod-up` |
| Apply a change to the Caddyfile | `docker restart eventra-prod-caddy-1` |
| Status | `make prod-ps` |
| Logs | `make prod-logs s=api` |
| Stop (data is kept) | `make prod-down` |
| Back up the database | `make prod-backup` |
| Free disk space from old builds | `docker image prune -f && docker builder prune -f` |

Copy backups to your laptop with `scp -i <key-file>.key ubuntu@<vm-ip>:Eventra/backups/<file>.dump .`

To restore one, replacing the current data:

```bash
docker stop eventra-prod-api-1 eventra-prod-worker-1 eventra-prod-seed-1
docker exec -i eventra-prod-postgres-1 pg_restore -U eventra -d eventra --clean --if-exists < backups/<file>.dump
make prod-up
```

After a reboot every service starts again by itself. To change `SEED_ADMIN_PASSWORD`, edit `.env.prod` and run `make prod-up`. The Postgres and RabbitMQ passwords are only read when their data volumes are first created, so editing them later locks the app out.

## 8. What protects the server

- Only ports 22, 80 and 443 are reachable; every other port is internal or bound to `127.0.0.1`.
- Webhooks to private, loopback, link-local and cloud metadata addresses are refused at connection time.
- Password hashing runs a limited number at a time, so a flood of logins cannot exhaust memory.
- App containers run as a non-root user with a read-only filesystem, no Linux capabilities and a memory limit.
- Logs are capped at 30 MB per service; old events are deleted after `EVENT_RETENTION_DAYS`.

Not covered: login and sign-up have no per-IP rate limit, and emails go to Mailpit instead of real inboxes.
