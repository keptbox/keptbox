#!/usr/bin/env python3
"""tools/package-repo-check.py takes a repository as it was signed, and none in which a single thing is another. Needs gpg and gpgv, no network and no key of anybody's."""
import gzip, hashlib, importlib.util, os, shutil, subprocess, sys, tempfile, unittest

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location('check', os.path.join(HERE, 'package-repo-check.py'))
check = importlib.util.module_from_spec(spec)
spec.loader.exec_module(check)
sha = lambda b: hashlib.sha256(b).hexdigest()


class Repository(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.mkdtemp(dir='/tmp')  # gpg's helper wants a short path
        cls.keys = {n: cls.key(n) for n in ('ours', 'other')}
        cls.made = cls.make('ours', '1.2.3')

    @classmethod
    def tearDownClass(cls):
        for n in cls.keys:
            subprocess.run(['gpgconf', '--homedir', f'{cls.tmp}/{n}', '--kill', 'all'], stderr=subprocess.DEVNULL)
        shutil.rmtree(cls.tmp)

    @classmethod
    def gpg(cls, who, *a):
        return subprocess.run(['gpg', '--homedir', f'{cls.tmp}/{who}', '--batch', '--quiet', '--yes', '--pinentry-mode', 'loopback', '--passphrase', '', *a], check=True, capture_output=True).stdout

    @classmethod
    def key(cls, who):
        os.mkdir(f'{cls.tmp}/{who}', 0o700)
        cls.gpg(who, '--quick-gen-key', who, 'ed25519', 'sign', 'never')
        with open(f'{cls.tmp}/{who}.asc', 'wb') as f:
            f.write(cls.gpg(who, '--armor', '--export'))
        return f'{cls.tmp}/{who}.asc'

    @classmethod
    def write(cls, repo, path, b):
        os.makedirs(os.path.dirname(f'{repo}/{path}'), exist_ok=True)
        with open(f'{repo}/{path}', 'wb') as f:
            f.write(b)

    @classmethod
    def sign(cls, repo, who):
        d, m = f'{repo}/apt/dists/stable', f'{repo}/rpm/repodata/repomd.xml'
        cls.gpg(who, '--clearsign', '-o', f'{d}/InRelease', f'{d}/Release')
        cls.gpg(who, '--armor', '--detach-sign', '-o', f'{d}/Release.gpg', f'{d}/Release')
        cls.gpg(who, '--armor', '--detach-sign', '-o', f'{m}.asc', m)

    @classmethod
    def make(cls, who, v):
        repo = f'{cls.tmp}/{who}-{v}'
        put = lambda path, b: cls.write(repo, path, b)
        deb, rpm = b'a deb of ' + v.encode(), b'an rpm of ' + v.encode()
        put(f'apt/pool/k_{v}-1_amd64.deb', deb)
        put(f'rpm/k-{v}-1.x86_64.rpm', rpm)
        packages = f'Package: keptbox-desktop\nVersion: {v}-1\nFilename: pool/k_{v}-1_amd64.deb\nSize: {len(deb)}\nSHA256: {sha(deb)}\n\n'.encode()
        lists = {'main/binary-amd64/Packages': packages, 'main/binary-amd64/Packages.gz': gzip.compress(packages)}
        for path, b in lists.items():
            put('apt/dists/stable/' + path, b)
            put('apt/dists/stable/main/binary-amd64/by-hash/SHA256/' + sha(b), b)
        put('apt/dists/stable/Release', ('Origin: KeptBox\nSHA256:\n' + ''.join(f' {sha(b)} {len(b)} {p}\n' for p, b in lists.items()) + 'SHA512:\n x 1 main/binary-amd64/Packages\n').encode())
        primary = gzip.compress(f'<metadata xmlns="a"><package><name>keptbox-desktop</name><version ver="{v}"/><checksum type="sha256">{sha(rpm)}</checksum><location href="k-{v}-1.x86_64.rpm"/></package></metadata>'.encode())
        put('rpm/repodata/p-primary.xml.gz', primary)
        put('rpm/repodata/repomd.xml', f'<repomd xmlns="b"><data type="primary"><checksum type="sha256">{sha(primary)}</checksum><location href="repodata/p-primary.xml.gz"/></data></repomd>'.encode())
        for d in ('apt', 'rpm'):
            shutil.copy(cls.keys[who], f'{repo}/{d}/keptbox.asc')
        shutil.copy(os.path.join(HERE, '..', 'desktop', 'linux', 'keptbox.repo'), f'{repo}/rpm/keptbox.repo')
        cls.sign(repo, who)
        return repo

    def files(self):
        return sorted(os.path.relpath(os.path.join(at, f), self.made) for at, _, fs in os.walk(self.made) for f in fs)

    def refused(self, why, change=lambda repo: None, version='1.2.3', of=None):
        with tempfile.TemporaryDirectory(dir='/tmp') as t:
            repo = f'{t}/r'
            shutil.copytree(of or self.made, repo)
            change(repo)
            with self.assertRaises((check.Wrong, OSError, ValueError, AttributeError, check.xml.ParseError), msg=why):
                check.check(repo, version, self.keys['ours'])

    def test_as_signed(self):
        check.check(self.made, '1.2.3', self.keys['ours'])

    def test_any_file_another_or_missing(self):
        self.assertGreater(len(self.files()), 12)
        for path in self.files():
            def more(repo):
                with open(f'{repo}/{path}', 'ab') as f:
                    f.write(b'<!-- -->\n')
            with self.subTest(path):
                self.refused(f'{path} with more in it', more)
                self.refused(f'{path} missing', lambda repo: os.remove(f'{repo}/{path}'))

    def test_what_nobody_signed(self):
        self.refused('a page', lambda repo: self.write(repo, 'rpm/index.html', b'x'))
        self.refused('a second package', lambda repo: self.write(repo, 'apt/pool/more.deb', b'x'))
        self.refused('a link', lambda repo: os.symlink('/etc/passwd', f'{repo}/apt/x'))

    def test_another_release_or_key(self):
        self.refused('an older one', version='1.2.4')
        self.refused('of another key', of=self.make('other', '1.2.3'))

        def keys_swapped(repo):  # its lists signed by ours, its key another: whoever adds it would trust that one from then on
            for d in ('apt', 'rpm'):
                shutil.copy(self.keys['other'], f'{repo}/{d}/keptbox.asc')
        self.refused('of ours, with another key beside', keys_swapped)

        def key_added(repo):
            for d in ('apt', 'rpm'):
                with open(f'{repo}/{d}/keptbox.asc', 'ab') as f, open(self.keys['other'], 'rb') as g:
                    f.write(g.read())
        self.refused('of ours, with a second key', key_added)

        def others_key_ours_said(repo):  # signed by another, with our key beside
            self.sign(repo, 'other')
        self.refused('signed by another', others_key_ours_said)


if __name__ == '__main__':
    unittest.main()
