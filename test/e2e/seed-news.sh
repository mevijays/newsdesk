#!/bin/bash
# Adds invented news stories and images to both local test sites. Run after seed.sh.
set -euo pipefail
cd "$(dirname "$0")"
for site in wp72 wp68; do
  echo -n "$site: "
  docker compose exec -T -u www-data "$site" php < news.php
done
