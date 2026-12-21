#!/usr/bin/env bash
# Local integration service helper. Requires Docker Compose v2.
set -euo pipefail

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo"

wait_tcp() {
  local host="$1" port="$2" name="$3"
  for _ in $(seq 1 90); do
    if (echo > "/dev/tcp/$host/$port") >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  echo "timed out waiting for $name on $host:$port" >&2
  return 1
}

wait_http() {
  local url="$1" name="$2"
  for _ in $(seq 1 90); do
    if curl -fsS "$url" >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  echo "timed out waiting for $name at $url" >&2
  return 1
}

up() {
  docker compose up -d
  wait_tcp 127.0.0.1 5432 postgres
  wait_tcp 127.0.0.1 5434 postgis
  wait_tcp 127.0.0.1 3306 mariadb
  wait_tcp 127.0.0.1 3308 mysql8
  wait_tcp 127.0.0.1 16379 redis
  wait_tcp 127.0.0.1 11211 memcached
  wait_http http://127.0.0.1:8025/api/v1/messages mailpit
  wait_http http://127.0.0.1:9000/minio/health/live minio
  wait_http http://127.0.0.1:9090/ s3mock
  wait_http http://127.0.0.1:18081/default/.well-known/openid-configuration oauth
  wait_http http://127.0.0.1:18082/simplesaml/saml2/idp/metadata.php saml
  for _ in $(seq 1 60); do
    if docker exec foundry-ldap ldapsearch -x -H ldap://127.0.0.1:389 \
      -D 'cn=admin,dc=example,dc=com' -w admin -b 'dc=example,dc=com' -s base >/dev/null 2>&1; then
      break
    fi
    sleep 1
  done
  if ! docker exec foundry-ldap ldapsearch -x -H ldap://127.0.0.1:389 \
    -D 'cn=admin,dc=example,dc=com' -w admin \
    -b 'uid=alice,ou=people,dc=example,dc=com' -s base >/dev/null 2>&1; then
    docker exec -i foundry-ldap ldapadd -x -H ldap://127.0.0.1:389 \
      -D 'cn=admin,dc=example,dc=com' -w admin < contrib/auth/testdata/ldap/users.ldif
  fi
  echo "integration services are ready"
}

down() {
  docker compose down -v
}

run_tests() {
  export TZ=UTC
  local pg='postgres://foundry:foundry@127.0.0.1:5432/foundry?sslmode=disable'
  local mariadb='mysql://foundry:foundry@127.0.0.1:3306/foundry'
  local mysql8='mysql://foundry:foundry@127.0.0.1:3308/foundry'
  local postgis='postgres://foundry:foundry@127.0.0.1:5434/foundry?sslmode=disable'

  TEST_DATABASE_URL="$pg" TEST_REQUIRE_SERVICES=TEST_DATABASE_URL TEST_REQUIRE_POSTGRES=1 \
    go test -count=1 -p 1 ./orm ./migrations ./forms ./contrib/admin ./fixtures ./sessions \
    ./cache ./testcase ./contrib/auth ./contrib/postgres ./db/postgres ./db/sqlite \
    ./internal/query ./i18n ./api ./jobs ./search ./audit ./tenancy ./oauth ./channels

  TEST_MYSQL_URL="$mariadb" TEST_MYSQL_ADMIN_URL='mysql://root:root@127.0.0.1:3306/' \
    TEST_REQUIRE_SERVICES=TEST_MYSQL_URL,TEST_MYSQL_ADMIN_URL TEST_REQUIRE_MYSQL=1 \
    go test -count=1 ./db/mysql ./orm ./conf ./migrations ./testcase ./cache ./contrib/auth ./contrib/admin ./jobs

  TEST_MYSQL_URL="$mysql8" TEST_MYSQL8_URL="$mysql8" \
    TEST_MYSQL_ADMIN_URL='mysql://root:root@127.0.0.1:3308/' \
    TEST_REQUIRE_SERVICES=TEST_MYSQL_URL,TEST_MYSQL_ADMIN_URL,TEST_MYSQL8_URL TEST_REQUIRE_MYSQL=1 \
    go test -count=1 ./db/mysql ./orm ./conf ./migrations ./testcase ./cache ./contrib/auth ./contrib/admin

  TEST_POSTGIS_URL="$postgis" TEST_REQUIRE_SERVICES=TEST_POSTGIS_URL \
    go test -count=1 ./db/postgres ./contrib/gis

  TEST_REQUIRE_SERVICES=TEST_SMTP_ADDR,TEST_SMTP_API_URL,TEST_OIDC_ISSUER,TEST_SAML_IDP_URL,TEST_SAML_SP_ENTITY_ID,TEST_SAML_SP_ACS_URL,TEST_LDAP_URL,TEST_LDAP_BASE_DN \
    TEST_SMTP_ADDR=127.0.0.1:1025 TEST_SMTP_API_URL=http://127.0.0.1:8025 \
    TEST_OIDC_ISSUER=http://127.0.0.1:18081/default \
    TEST_SAML_IDP_URL=http://127.0.0.1:18082 \
    TEST_SAML_SP_ENTITY_ID=http://127.0.0.1:18083/sp \
    TEST_SAML_SP_ACS_URL=http://127.0.0.1:18083/sp/acs \
    TEST_LDAP_URL=ldap://127.0.0.1:1389 TEST_LDAP_BASE_DN=dc=example,dc=com \
    TEST_LDAP_BIND_DN=cn=admin,dc=example,dc=com TEST_LDAP_BIND_PASSWORD=admin \
    TEST_LDAP_USERNAME=alice TEST_LDAP_PASSWORD=secret TEST_LDAP_EMAIL=alice@example.com \
    TEST_LDAP_USER_DN_FORMAT='uid=%s,ou=people,dc=example,dc=com' \
    TEST_LDAP_DIRECT_USERNAME=bob \
    bash -c 'go test -race -count=1 ./email -run TestSMTPBackendIntegration && go test -race -count=1 ./contrib/auth -run "TestSocialLoginOIDCIntegration|TestSAMLSimpleSAMLphpIntegration|TestLDAPBackendIntegration"'

  TEST_REQUIRE_SERVICES=TEST_REDIS_ADDR,TEST_MEMCACHED_ADDR \
    TEST_REDIS_ADDR=127.0.0.1:16379 TEST_MEMCACHED_ADDR=127.0.0.1:11211 \
    go test -race -count=1 ./cache -run 'TestRedisCacheIntegrationLoad|TestMemcachedCacheIntegrationLoad'

  TEST_REQUIRE_SERVICES=TEST_S3_ENDPOINT TEST_S3_ENDPOINT=http://127.0.0.1:9090 \
    TEST_S3_BUCKET=foundry-test TEST_S3_ACCESS_KEY=foo TEST_S3_SECRET_KEY=bar \
    go test -race -count=1 ./files -run TestS3StorageIntegration
  TEST_REQUIRE_SERVICES=TEST_S3_ENDPOINT TEST_S3_ENDPOINT=http://127.0.0.1:9000 \
    TEST_S3_BUCKET=foundry-test TEST_S3_ACCESS_KEY=foundry TEST_S3_SECRET_KEY=foundry123 \
    go test -race -count=1 ./files -run TestS3StorageIntegration
}

case "${1:-}" in
  up) up ;;
  down) down ;;
  test) run_tests ;;
  all) up; run_tests ;;
  *)
    echo "usage: $0 {up|down|test|all}" >&2
    exit 2
    ;;
esac
