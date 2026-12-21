import copy
import importlib.util
import pathlib
import unittest

spec = importlib.util.spec_from_file_location('preflight', pathlib.Path(__file__).with_name('verify-prod-config.py'))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class ProductionConfigTests(unittest.TestCase):
    def setUp(self):
        self.revision = 'a' * 40
        self.config = {'services': {}}
        for name, image in [('web', 'web'), ('api', 'auth'), ('backend', 'backend'), ('backend-migrate', 'backend')]:
            self.config['services'][name] = {'image': 'registry/namespace/seller-ops-' + image + ':' + self.revision, 'environment': {}}
        backend = {'APP_ENV': 'prod', 'MIGRATE_MODE': 'dry-run', 'MYSQL_DSN': 'app:secret@tcp(db:3306)/seller_screening_prod?parseTime=true'}
        self.config['services']['backend']['environment'] = backend
        self.config['services']['backend-migrate']['environment'] = copy.deepcopy(backend)
        self.config['services']['api']['environment'] = {'DATABASE_URL': 'app:secret@tcp(db:3306)/seller_ops'}
        self.config['services']['db'] = {'volumes': [{'source': 'mysql', 'target': '/var/lib/mysql'}]}

    def check(self, database='seller_screening_prod'):
        module.verify(self.config, self.revision, database)

    def test_accepts_consistent_release(self):
        self.check()

    def test_rejects_old_auth_image(self):
        self.config['services']['api']['image'] = 'registry/seller-ops-auth:old'
        with self.assertRaises(AssertionError): self.check()

    def test_rejects_different_migration_database(self):
        self.config['services']['backend-migrate']['environment']['MYSQL_DSN'] = 'app:secret@tcp(db:3306)/another'
        with self.assertRaises(AssertionError): self.check()

    def test_rejects_writable_migration(self):
        self.config['services']['backend-migrate']['environment']['MIGRATE_MODE'] = 'apply'
        with self.assertRaises(AssertionError): self.check()

    def test_rejects_shared_auth_business_database(self):
        self.config['services']['api']['environment']['DATABASE_URL'] = self.config['services']['backend']['environment']['MYSQL_DSN']
        with self.assertRaises(AssertionError): self.check()

    def test_rejects_dev_database(self):
        for name in ['backend', 'backend-migrate']:
            self.config['services'][name]['environment']['MYSQL_DSN'] = 'app:secret@tcp(db:3306)/seller_dev'
        with self.assertRaises(AssertionError): self.check('seller_dev')

    def test_rejects_fixture_mode(self):
        self.config['services']['web']['environment']['ECOM_BROWSER_FIXTURE'] = '1'
        with self.assertRaises(AssertionError): self.check()

    def test_rejects_missing_persistence(self):
        self.config['services']['db']['volumes'] = []
        with self.assertRaises(AssertionError): self.check()


if __name__ == '__main__':
    unittest.main()
