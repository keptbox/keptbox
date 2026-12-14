"""The promo's narration, one line per scene (voice.txt: scene|text), read by a voice of ElevenLabs through
the Voyslity API (https://voyslity.com/docs.php). The key is read from VOYS_KEY and never written down.

    VOYS_KEY=... python3 -I promo/video/voice.py VOICE_ID OUT_DIR --one
    python3 -I promo/video/split.py OUT_DIR/one.mp3 public/voice2

--one reads all of it in one go, so that the tone stays the same from line to line (2026-12-06, the owner:
lines read one by one sounded different), twice (one.mp3, one-b.mp3); split.py cuts the better one into the
lines. Without it each line is read alone, also twice (NAME.mp3, NAME-b.mp3):

    VOYS_KEY=... python3 -I promo/video/voice.py VOICE_ID OUT_DIR [scene,scene]

The video's narration: voice sd63ZkbzEI8aQTTWX7VK, model eleven_v3. Costs one credit a character (about 455).
"""

import base64
import json
import os
import sys
import time
import urllib.error
import urllib.request

API = 'https://api.voyslity.com/api.php'


def call(key, url, body=None):
    req = urllib.request.Request(url, data=json.dumps(body).encode() if body else None, method='POST' if body else 'GET',
                                 headers={'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json'})
    try:
        with urllib.request.urlopen(req, timeout=300) as r:
            return json.load(r)
    except urllib.error.HTTPError as e:
        return {'status': 'error', 'http': e.code, 'message': e.read().decode(errors='replace')[:300]}


def read(key, voice, text):
    # Asked for in the background (the API wants it so since 2026-12), then asked after until done; never sent again.
    r = call(key, API, {'text': text, 'voice_id': voice, 'model_id': 'eleven_v3', 'v3_stability': 'natural', 'async': True})
    job = r.get('job_id')
    for _ in range(200):
        if not job or r.get('status') in ('success', 'error', 'failed'):
            break
        time.sleep(4)
        r = call(key, API + '?action=status&job_id=' + job)
    if r.get('status') != 'success':
        raise SystemExit(f'not read: {r}')
    return r['data']


def main():
    voice, out = sys.argv[1], sys.argv[2]
    one = len(sys.argv) > 3 and sys.argv[3] == '--one'
    only = sys.argv[3].split(',') if len(sys.argv) > 3 and not one else None
    key = os.environ['VOYS_KEY']
    os.makedirs(out, exist_ok=True)
    here = os.path.dirname(os.path.abspath(__file__))
    if one:
        # A blank line between the lines: the longer pause split.py cuts at.
        text = '\n\n'.join(line.split('|', 1)[1] for line in open(os.path.join(here, 'voice.txt'), encoding='utf-8').read().splitlines() if line.strip())
        d = read(key, voice, text)
        open(os.path.join(out, 'one.mp3'), 'wb').write(base64.b64decode(d['audio_base64']))
        if d.get('audio_base64_2'):
            open(os.path.join(out, 'one-b.mp3'), 'wb').write(base64.b64decode(d['audio_base64_2']))
        print('read in one go; credits left', d.get('remaining_credits'))
        return
    for line in open(os.path.join(here, 'voice.txt'), encoding='utf-8').read().splitlines():
        name, text = line.split('|', 1)
        if only and name not in only:
            continue
        d = read(key, voice, text)
        open(os.path.join(out, name + '.mp3'), 'wb').write(base64.b64decode(d['audio_base64']))
        if d.get('audio_base64_2'):
            open(os.path.join(out, name + '-b.mp3'), 'wb').write(base64.b64decode(d['audio_base64_2']))
        print(name, 'credits left', d.get('remaining_credits'))
        time.sleep(7)  # at most 10 a minute


if __name__ == '__main__':
    main()
