#!/usr/bin/env python3
"""Whether a package repository (tools/package-repo.sh) is the one KeptBox signed, before it goes where people add it.

  tools/package-repo-check.py REPOSITORY VERSION [KEY]

REPOSITORY is its folder with apt/ and rpm/. A system that adds it takes the key it finds there, and only from then on refuses what others signed: so the key
is held against KEY, desktop/linux/keptbox-packages.asc of this source. All that is in the folder must be known here, and be signed, or be in a list that is.
"""
import gzip, hashlib, os, re, subprocess, sys, tempfile
import xml.etree.ElementTree as xml

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'desktop', 'linux')


class Wrong(Exception):
    pass


def check(repo, version, key):
    left, whole = set(), {}
    for at, folders, files in os.walk(repo):
        for name in folders + files:
            path = os.path.join(at, name)
            if os.path.islink(path) or not (os.path.isdir(path) or os.path.isfile(path)):
                raise Wrong(f'{os.path.relpath(path, repo)} is neither a file nor a folder')
        left |= {os.path.relpath(os.path.join(at, name), repo) for name in files}

    def read(path):  # once: what is left at the end is what nobody asked about
        if path not in whole:
            if path not in left:
                raise Wrong(f'{path} is missing')
            left.remove(path)
            with open(os.path.join(repo, path), 'rb') as f:
                whole[path] = f.read()
        return whole[path]

    def same(path, sha256):
        if hashlib.sha256(read(path)).hexdigest() != sha256:
            raise Wrong(f'{path} is not what the signed list says')

    with open(key, 'rb') as f:
        pinned = f.read()
    for path in ('apt/keptbox.asc', 'rpm/keptbox.asc'):
        if read(path) != pinned:
            raise Wrong(f'{path} is another key')
    with open(os.path.join(HERE, 'keptbox.repo'), 'rb') as f:
        if read('rpm/keptbox.repo') != f.read():
            raise Wrong('rpm/keptbox.repo is not the one of this source')

    with tempfile.TemporaryDirectory() as tmp:
        ring, said = os.path.join(tmp, 'ring'), os.path.join(tmp, 'said')
        subprocess.run(['gpg', '--homedir', tmp, '--batch', '--quiet', '--dearmor', '-o', ring, key], check=True, stderr=subprocess.DEVNULL)

        def signed(*paths, to=()):
            text = read(paths[0]).decode()
            if text.count('-----BEGIN ') != 1 + bool(to) or not text.startswith('-----BEGIN PGP SIGN') or not text.endswith('\n-----END PGP SIGNATURE-----\n'):
                raise Wrong(f'{paths[0]} holds more than a signature')
            for p in paths[1:]:
                read(p)
            if subprocess.run(['gpgv', '--keyring', ring, *to, *(os.path.join(repo, p) for p in paths)], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode:
                raise Wrong(f'the signature of {paths[-1]} does not hold')

        release = read('apt/dists/stable/Release')
        signed('apt/dists/stable/Release.gpg', 'apt/dists/stable/Release')
        signed('apt/dists/stable/InRelease', to=('--output', said))
        with open(said, 'rb') as f:
            if f.read().strip() != release.strip():
                raise Wrong('InRelease and Release say different things')
        signed('rpm/repodata/repomd.xml.asc', 'rpm/repodata/repomd.xml')

    # apt: Release lists the lists, and the one list the one package.
    lists, d = {}, 'apt/dists/stable/'
    for line in release.decode().partition('\nSHA256:\n')[2].split('\n'):
        if not line.startswith(' '):
            break
        sha, _, path = line.split()
        lists[path] = sha
    if set(lists) != {'main/binary-amd64/Packages', 'main/binary-amd64/Packages.gz'}:
        raise Wrong('Release lists something else than the packages')
    for path, sha in lists.items():
        same(d + path, sha)
        same(f'{d}main/binary-amd64/by-hash/SHA256/{sha}', sha)
    packages = read(d + 'main/binary-amd64/Packages')
    if gzip.decompress(read(d + 'main/binary-amd64/Packages.gz')) != packages:
        raise Wrong('Packages and Packages.gz say different things')
    one = {k: re.findall(rf'^{k}: (.*)$', packages.decode(), re.M) for k in ('Package', 'Version', 'Filename', 'SHA256')}
    if any(len(v) != 1 for v in one.values()) or one['Package'] != ['keptbox-desktop'] or one['Version'][0].rpartition('-')[0] != version:
        raise Wrong(f'the package for apt is not {version}: {one}')
    same('apt/' + one['Filename'][0], one['SHA256'][0])

    # rpm: the same way.
    def tree(raw):
        for e in (t := xml.fromstring(raw)).iter():
            e.tag = e.tag.rpartition('}')[2]
        return t

    primary = b''
    for data in tree(read('rpm/repodata/repomd.xml')).iter('data'):
        path = 'rpm/' + data.find('location').get('href')
        same(path, data.find('checksum').text)
        if data.get('type') == 'primary':
            primary = gzip.decompress(read(path))
    found = list(tree(primary or b'<none/>').iter('package'))
    if len(found) != 1 or found[0].findtext('name') != 'keptbox-desktop' or found[0].find('version').get('ver') != version:
        raise Wrong(f'the package for rpm is not {version}')
    if found[0].find('checksum').get('type') != 'sha256':
        raise Wrong('the package for rpm has no SHA-256')
    same('rpm/' + found[0].find('location').get('href'), found[0].findtext('checksum'))
    if left:
        raise Wrong(f'nobody signed {sorted(left)}')


if __name__ == '__main__':
    if len(sys.argv) not in (3, 4):
        sys.exit(__doc__)
    try:
        check(sys.argv[1], sys.argv[2], (sys.argv[3:] or [os.path.join(HERE, 'keptbox-packages.asc')])[0])
    except (Wrong, OSError, ValueError, AttributeError, xml.ParseError, subprocess.CalledProcessError) as e:
        sys.exit(f'not the repository KeptBox signed: {e}')
    print(f'the package repository of {sys.argv[2]}, signed by KeptBox')
