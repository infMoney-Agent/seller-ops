import hashlib,os,pathlib,subprocess,tempfile,unittest

SCRIPT=pathlib.Path(__file__).with_name('deploy-prod.sh')
class ProductionChunkTests(unittest.TestCase):
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory();self.addCleanup(self.tmp.cleanup)
  self.home=pathlib.Path(self.tmp.name);self.state=self.home/'state'
  self.revision='1'*40;self.archive='2'*64
  self.folder=self.state/'incoming'/self.revision/'backend'/self.archive;self.folder.mkdir(parents=True)
  (self.folder/'.ready').touch()
  config=self.home/'.config/seller-ops-cd';config.mkdir(parents=True)
  (config/'prod.env').write_text(f'REPO_DIR={self.home}\nSTATE_DIR={self.state}\nCOMPOSE_ENV={self.home}/empty\nCOMPOSE_PROJECT=chunk-test\n')
 def run_chunk(self,payload,expected=b'good'):
  digest=hashlib.sha256(expected).hexdigest()
  env={**os.environ,'HOME':str(self.home),'SSH_ORIGINAL_COMMAND':f'chunk {self.revision} backend {self.archive} 000 {digest}'}
  return subprocess.run(['bash',str(SCRIPT)],env=env,input=payload,stdout=subprocess.PIPE,stderr=subprocess.PIPE)
 def test_acknowledge_only_verified_cached_chunk(self):
  (self.folder/'000.part').write_bytes(b'good')
  result=self.run_chunk(b'body need not be retransmitted')
  self.assertEqual(result.returncode,0,result.stderr)
  self.assertIn(b'Already received',result.stdout)
 def test_replace_corrupt_cached_chunk_with_verified_input(self):
  (self.folder/'000.part').write_bytes(b'bad')
  result=self.run_chunk(b'good')
  self.assertEqual(result.returncode,0,result.stderr)
  self.assertEqual((self.folder/'000.part').read_bytes(),b'good')
 def test_reject_corrupt_input_without_acknowledgement(self):
  (self.folder/'000.part').write_bytes(b'bad')
  result=self.run_chunk(b'evil')
  self.assertNotEqual(result.returncode,0)
  self.assertNotIn(b'Already received',result.stdout)
  self.assertEqual((self.folder/'000.part').read_bytes(),b'bad')
if __name__=='__main__':unittest.main()
