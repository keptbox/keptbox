#!/bin/bash
# Every check a change has to pass, one line each, and a failure's last lines. Ends with 0 only if all passed.
#   tools/check.sh                 all of them
#   tools/check.sh server web      only those: server, postgres, web, site, e2e, api, mobile
# The whole output of each is in $WORK/check-<name>.log.
. "$(dirname "$0")/env.sh"
want=${*:-server postgres web site e2e api mobile}
bad=0
step() { # name, command line
  local name=$1 log="$WORK/check-$1.log"; shift
  if "$@" > "$log" 2>&1; then echo "PASS $name"; else echo "FAIL $name  ($log)"; tail -25 "$log" | cut -c1-200; bad=1; fi
}
for w in $want; do case $w in
  server) step server bash -c "cd '$ROOT/server' && go vet ./... && CGO_ENABLED=1 go test -race -count=1 -timeout 60m ./... && test -z \"\$(gofmt -l .)\"";;
  # The same Go tests on PostgreSQL (ADR 0040), in a container tools/postgres.sh starts.
  postgres) step postgres bash -c "url=\$(bash '$ROOT/tools/postgres.sh') && cd '$ROOT/server' && KEPT_TEST_DB=postgres KEPT_TEST_POSTGRES=\$url go test -count=1 -p 2 ./..."
          step managed-postgres bash "$ROOT/tools/managed-postgres.sh";;
  web)    step web bash -c "cd '$ROOT/web' && pnpm check";;
  site)   step site bash -c "cd '$ROOT/site' && pnpm install --frozen-lockfile && pnpm build"
          step package-repository python3 -I "$ROOT/tools/package-repo-check_test.py";;
  e2e)    step build bash -c "cd '$ROOT' && make build"
          step e2e host sh -c "$MOBILE_ENV; cd '$ROOT/web' && ./node_modules/.bin/playwright test";;
  api)    step api bash -c "cd '$ROOT/web' && pnpm --package=@redocly/cli@2.99.0 dlx redocly lint ../api/openapi.yaml";;
  mobile) step mobile host sh -c "$MOBILE_ENV; cd '$ROOT/mobile' && flutter analyze --no-pub && flutter test --no-pub && flutter build apk --debug && cd android && ./gradlew :app:testDebugUnitTest :keptbox_folders:testDebugUnitTest -q; r=\$?; ./gradlew --stop >/dev/null 2>&1; exit \$r";;
  *) echo "unknown: $w"; bad=1;;
esac; done
[ $bad = 0 ] && echo ALL PASSED || echo SOMETHING FAILED
exit $bad
