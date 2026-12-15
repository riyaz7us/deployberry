package backups

import (
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	engineMySQL    = "mysql" // and MariaDB
	enginePostgres = "postgres"

	databaseStartTimeout = 5 * time.Minute
)

// The scripts run inside the database's container, with the clients and the credentials it already
// has. No password appears on the server's command line.

// readSecrets defines first, which prints the first of some variables that has a value. Like the
// official images, it also reads the file that NAME_FILE names.
const readSecrets = `
set -eu
secret() {
  eval "value=\${$1:-}"
  eval "file=\${$1_FILE:-}"
  if [ -z "$value" ] && [ -n "$file" ] && [ -r "$file" ]; then value=$(cat "$file"); fi
  printf %s "$value"
}
first() {
  for name in "$@"; do
    found=$(secret "$name")
    if [ -n "$found" ]; then printf %s "$found"; return; fi
  done
}
`

// mysqlLogin logs in as root, or as the app's user when the root password is not known.
const mysqlLogin = readSecrets + `
sql=$(command -v mariadb || command -v mysql)
user=root
MYSQL_PWD=$(first MARIADB_ROOT_PASSWORD MYSQL_ROOT_PASSWORD)
export MYSQL_PWD
if ! "$sql" -uroot -e 'SELECT 1' >/dev/null 2>&1; then
  user=$(first MARIADB_USER MYSQL_USER)
  MYSQL_PWD=$(first MARIADB_PASSWORD MYSQL_PASSWORD)
  if [ -z "$user" ]; then echo "The root password in the container's environment does not work" >&2; exit 1; fi
  "$sql" -u"$user" -e 'SELECT 1' >/dev/null
fi
`

// mysqlDump exports all databases, and the accounts with their permissions. The system tables are not
// exported: they belong to one server version, and hold accounts that the image manages itself.
const mysqlDump = mysqlLogin + `
dump=$(command -v mariadb-dump || command -v mysqldump)
options="--single-transaction --quick --routines --events --triggers --hex-blob --default-character-set=utf8mb4"
help=$("$dump" --help 2>/dev/null || true)
case $help in *--set-gtid-purged*) options="$options --set-gtid-purged=OFF";; esac
case $help in *--no-tablespaces*) options="$options --no-tablespaces";; esac

newline='
'
databases=$("$sql" -u"$user" -N -B -r -e "SELECT schema_name FROM information_schema.schemata WHERE schema_name NOT IN ('mysql','information_schema','performance_schema','sys')")
set --
IFS=$newline
for name in $databases; do set -- "$@" "$name"; done
unset IFS
if [ $# -gt 0 ]; then "$dump" -u"$user" $options --databases "$@"; fi

[ "$user" = root ] || exit 0
where="User NOT IN ('','root','PUBLIC','mysql','mariadb.sys','mysql.sys','mysql.session','mysql.infoschema','healthcheck')"
case $("$sql" -uroot -N -B -e 'SELECT VERSION()') in *[Mm]aria*) where="$where AND is_role='N'";; esac
hex=""
if "$sql" -uroot -e 'SET SESSION print_identified_with_as_hex=1' >/dev/null 2>&1; then hex="SET SESSION print_identified_with_as_hex=1;"; fi
accounts=$("$sql" -uroot -N -B -r -e "SELECT CONCAT(QUOTE(User),'@',QUOTE(Host)) FROM mysql.user WHERE $where")
IFS=$newline
for account in $accounts; do
  create=$("$sql" -uroot -N -B -r -e "$hex SHOW CREATE USER $account")
  grants=$("$sql" -uroot -N -B -r -e "SHOW GRANTS FOR $account")
  printf '\nDROP USER IF EXISTS %s;\n%s;\n' "$account" "$create"
  for grant in $grants; do printf '%s;\n' "$grant"; done
done
`

const mysqlImport = mysqlLogin + `
"$sql" -u"$user" --default-character-set=utf8mb4 --binary-mode
if [ "$user" = root ]; then "$sql" -uroot -e 'FLUSH PRIVILEGES'; fi
`

// While an image sets up a new database, its server does not listen on TCP yet.
const mysqlReady = `
admin=$(command -v mariadb-admin || command -v mysqladmin)
"$admin" ping -h127.0.0.1 --silent
`

const postgresLogin = readSecrets + `
user=$(first POSTGRES_USER)
user=${user:-postgres}
PGPASSWORD=$(first POSTGRES_PASSWORD)
export PGPASSWORD
`

// postgresDump exports the roles and every database. The role that owns the server exists already
// when the export is read, so only its creation is left out.
const postgresDump = postgresLogin + `
owner=$(psql -X -U "$user" -d template1 -Atc 'SELECT quote_ident(current_user)')
globals=$(pg_dumpall -U "$user" --globals-only)
printf '%s\n' "$globals" | grep -v -x -F "CREATE ROLE $owner;"
databases=$(psql -X -U "$user" -d template1 -Atc 'SELECT datname FROM pg_database WHERE datallowconn AND NOT datistemplate ORDER BY datname')
IFS='
'
for name in $databases; do
  pg_dump -U "$user" --create --clean --if-exists "$name"
done
`

const postgresImport = postgresLogin + `
psql -X -q -v ON_ERROR_STOP=1 -U "$user" -d template1 >/dev/null
`

const postgresReady = postgresLogin + `
pg_isready -q -h 127.0.0.1 -U "$user"
`

type engineScripts struct{ dump, load, ready string }

var scripts = map[string]engineScripts{
	engineMySQL:    {mysqlDump, mysqlImport, mysqlReady},
	enginePostgres: {postgresDump, postgresImport, postgresReady},
}

// execInContainer runs a script in a container. Its errors are in the returned error.
func execInContainer(ctx context.Context, containerID, script string, stdin io.Reader, stdout io.Writer) error {
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", containerID, "sh", "-c", script)
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, &stderr
	if err := cmd.Run(); err != nil {
		return commandError(err, stderr.String())
	}
	return nil
}

func commandError(err error, output string) error {
	output = strings.TrimSpace(output)
	if len(output) > 2000 {
		output = "… " + output[len(output)-2000:]
	}
	if output == "" {
		return errs.Wrap(err, "The command failed")
	}
	return errs.Wrap(err, output) // the command's own words say what went wrong
}

// exportDatabase writes a database's contents to a file that only root can read.
func exportDatabase(ctx context.Context, db database, file string) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errs.Wrap(err, "Failed to create the database export file")
	}
	err = execInContainer(ctx, db.containerID, scripts[db.Engine].dump, nil, f)
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("failed to export the database of %s: %w", db.Service, err)
	}
	return nil
}

// waitForDatabase waits until a database that was just created accepts connections. stopped reports
// whether its container has given up.
func waitForDatabase(ctx context.Context, db database, stopped func() bool) error {
	ctx, cancel := context.WithTimeout(ctx, databaseStartTimeout)
	defer cancel()
	var last error
	for {
		if last = execInContainer(ctx, db.containerID, scripts[db.Engine].ready, nil, io.Discard); last == nil {
			return nil
		}
		if stopped() {
			return fmt.Errorf("the database of %s stopped while starting", db.Service)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the database of %s did not start in time: %w", db.Service, last)
		case <-time.After(time.Second):
		}
	}
}

// importDatabase loads an export that write produces.
func importDatabase(ctx context.Context, db database, write func(io.Writer) error) error {
	reader, writer := io.Pipe()
	written := make(chan error, 1)
	go func() {
		err := write(writer)
		if err != nil {
			// Not EOF: the database client must not take a broken export for a complete one
			writer.CloseWithError(err)
		} else {
			writer.Close()
		}
		written <- err
	}()
	err := execInContainer(ctx, db.containerID, scripts[db.Engine].load, reader, io.Discard)
	reader.CloseWithError(errors.New("the import ended")) // if it did not read everything
	if writeErr := <-written; err == nil {
		err = writeErr
	}
	if err != nil {
		return fmt.Errorf("failed to import the database of %s: %w", db.Service, err)
	}
	return nil
}
