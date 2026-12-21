#!/usr/bin/env python3
"""Check the rendered production configuration without printing credentials."""
import json
import re
import sys


def verify(config, revision, business_database):
    services = config['services']
    for name, image in [('web', 'web'), ('api', 'auth'), ('backend', 'backend'), ('backend-migrate', 'backend')]:
        assert services[name]['image'].endswith('/seller-ops-' + image + ':' + revision), name + ': unexpected image revision'
    backend = services['backend']['environment']
    migrate = services['backend-migrate']['environment']
    auth = services['api']['environment']
    assert backend.get('APP_ENV') == 'prod', 'APP_ENV must be prod'
    assert backend.get('MIGRATE_MODE') == 'dry-run', 'Production must check existing schema before serving'
    assert migrate.get('APP_ENV') == 'prod', 'Migration must target prod'
    assert migrate.get('MIGRATE_MODE') == 'dry-run', 'Production migration must be read-only'
    dsn = backend.get('MYSQL_DSN', '')
    assert dsn == migrate.get('MYSQL_DSN'), 'Backend and migration databases differ'
    def database(value):
        match = re.search(r'@tcp\([^)]*\)/([^?]+)', value)
        assert match, 'Expected a MySQL TCP DSN'
        return match.group(1)
    assert re.fullmatch(r'[A-Za-z0-9_]+', business_database), 'Invalid production database name'
    assert database(dsn) == business_database, 'Unexpected production business database'
    assert database(auth.get('DATABASE_URL', '')) != business_database, 'Authentication and business data must use separate databases'
    assert 'test' not in business_database.lower() and 'dev' not in business_database.lower(), 'Production must not use a development/test database'
    for name in ['web', 'api', 'backend', 'backend-migrate']:
        env = services[name].get('environment', {})
        assert not any(env.get(k) in ('1', 'true', True) for k in ['SCREENING_BROWSER_FIXTURE', 'ECOM_BROWSER_FIXTURE']), 'Browser fixtures must be disabled'
    assert services['db'].get('volumes'), 'Database persistence is required'


if __name__ == '__main__':
    try:
        verify(json.load(sys.stdin), sys.argv[1], sys.argv[2])
    except (AssertionError, KeyError, ValueError, IndexError) as error:
        print('Production preflight failed:', str(error), file=sys.stderr)
        sys.exit(1)
    print('Production image versions and database isolation verified')
