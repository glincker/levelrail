# Measurement harness

Repeatable host and deploy measurements, so engine decisions rest on numbers
taken the same way every time. Bash scripts, no build step. Memory numbers need
Linux; macOS only gets a coarse host total. Every script has `--help`.

| Script | Measures |
| --- | --- |
| `host-footprint.sh` | Whole-host used memory, watched process totals (control plane, agent, dockerd, containerd, shims, conmon), cgroup memory, top RSS |
| `per-app-overhead.sh` | MB per idle app and the marginal curve over a list of app counts, per runtime (`--via api` is untested) |
| `deploy-timing.sh` | Deploy API call to first HTTP 200, plus the server's per-phase durations |
| `install-timing.sh` | Wall time per installer phase on a throwaway host |
| `compare-table.sh` | Merges result files into a markdown runtime comparison table |
| `selftest.sh` | Checks flags, refusals, parsing and arithmetic with fake `docker`, `ps` and `curl`. Not covered: podman, nerdctl, `--via api`, a real install, macOS memory |

## Run

```sh
scripts/measure/host-footprint.sh --label idle --out ~/measure-results
scripts/measure/per-app-overhead.sh --yes --runtime docker --counts 1,5,10,30 --out ~/measure-results
scripts/measure/per-app-overhead.sh --yes --runtime podman --label podman-crun --out ~/measure-results
LEVELRAIL_TOKEN=... scripts/measure/deploy-timing.sh --yes --api-url http://127.0.0.1:8080 \
  --app demo --url https://demo.example.com --image-b nginx:stable-alpine --runs 5 --label default
sudo scripts/measure/install-timing.sh --i-understand-this-installs-on-this-host --out /root/measure-results
scripts/measure/compare-table.sh ~/measure-results/*.tsv > ~/measure-results/table.md
scripts/measure/selftest.sh
```

## Rules

- Results go to `--out` (default `~/measure-results`). The scripts refuse a
  path inside this repo: raw numbers stay out of the tree until reviewed.
- `per-app-overhead.sh` and `deploy-timing.sh` need `--yes`; `install-timing.sh`
  needs its long flag. They start containers, trigger deploys or install software.
- `per-app-overhead.sh` removes what it created, found by its run label.
- No script changes settings. `deploy-timing.sh --help` lists the commands to
  read and change deploy gate settings; label each run and use `--compare`.
- Run as root for PSS (other users' `smaps_rollup`); otherwise PSS is `NA`.
- One idle host, three runs per cell (the table shows the median and run count), same kernel and images.
- API tokens come from `LEVELRAIL_TOKEN` or `--token-file`, never from argv.
