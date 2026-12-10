#!/bin/bash
# Installs and seeds both test sites. Safe to run again.
# Writes generated application passwords to test/e2e/.state/sites.json (git-ignored).
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p .state
PASS='newsdesk-test-only'

docker compose up -d

# The long-lived tool containers keep each wp-cli call fast.
docker compose --profile tools run -d --name newsdesk-e2e-tool72 cli72 sleep infinity >/dev/null 2>&1 || docker start newsdesk-e2e-tool72 >/dev/null
docker compose --profile tools run -d --name newsdesk-e2e-tool68 cli68 sleep infinity >/dev/null 2>&1 || docker start newsdesk-e2e-tool68 >/dev/null

seed_site() { # tool-container port version
  local tool=$1 port=$2 ver=$3
  wp() { docker exec "$tool" wp --path=/var/www/html "$@"; }

  for _ in $(seq 90); do
    docker exec "$tool" test -f /var/www/html/wp-config.php && break
    sleep 1
  done

  if ! wp core is-installed 2>/dev/null; then
    wp core install --url="http://localhost:$port" --title="NewsDesk Test $ver" \
      --admin_user=admin --admin_password="$PASS" --admin_email=admin@example.test --skip-email
    wp rewrite structure '/%postname%/'
    wp option update timezone_string 'Asia/Kolkata'
    wp role create desk_chief 'Desk Chief' --clone=editor
    for r in editor author contributor; do
      wp user create "$r" "$r@example.test" --role="$r" --user_pass="$PASS" --display_name="Test $r"
    done
    wp user create chief chief@example.test --role=desk_chief --user_pass="$PASS" --display_name="Test chief"
    for c in Politics Sport Business; do wp term create category "$c"; done
    for i in $(seq 12); do
      st=publish
      [ $((i % 4)) -ne 0 ] || st=draft
      [ $((i % 5)) -ne 0 ] || st=pending
      wp post create --post_title="Seed story $i" --post_status="$st" --post_author=$(((i % 3) + 1)) \
        --post_content="<!-- wp:paragraph --><p>Seed body $i</p><!-- /wp:paragraph -->"
    done
  fi
}

app_passwords() { # tool-container
  local sep=''
  for u in admin editor author contributor chief; do
    printf '%s"%s":"%s"' "$sep" "$u" \
      "$(docker exec "$1" wp --path=/var/www/html user application-password create "$u" "newsdesk-tests-$(date +%s)" --porcelain)"
    sep=','
  done
}

seed_site newsdesk-e2e-tool72 8172 7.2
seed_site newsdesk-e2e-tool68 8168 6.8

if [ ! -s .state/sites.json ]; then
  a=$(app_passwords newsdesk-e2e-tool72)
  b=$(app_passwords newsdesk-e2e-tool68)
  cat > .state/sites.json <<EOF
{
  "wp72": {"url":"http://localhost:8172","tlsUrl":"https://localhost:8472","version":"7.2","password":"$PASS","appPasswords":{$a}},
  "wp68": {"url":"http://localhost:8168","tlsUrl":"https://localhost:8468","version":"6.8","password":"$PASS","appPasswords":{$b}}
}
EOF
fi
docker compose cp tls:/data/caddy/pki/authorities/local/root.crt .state/ca.crt
echo "Seeded. Details in test/e2e/.state/sites.json"
