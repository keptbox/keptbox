"""The promo's narration through the SesLab API (https://seslab.com.tr/api), read in one go so the tone stays
the same from line to line; split.py cuts it into the lines. The key is read from SESLAB_KEY, never written.

    SESLAB_KEY=... python3 -I promo/video/seslab.py VOICE_ID OUT.mp3 [voice-natural|voice-natural-v4] [voice.txt]

Costs a credit a character with voice-natural (two with v4). A voice not offered with v4 says so (422).
"""
import json, os, sys, time, urllib.request

BASE = 'https://seslab.com.tr/api/v1'


def call(method, path, key, body=None):
    req = urllib.request.Request(BASE + path, method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json'})
    try:
        with urllib.request.urlopen(req, timeout=120) as r:
            return r.status, json.load(r)
    except urllib.error.HTTPError as e:
        raise SystemExit(f'{e.code}: {e.read().decode()[:300]}')


def main():
    key = os.environ.get('SESLAB_KEY') or sys.exit('SESLAB_KEY is not set')
    voice, out = sys.argv[1], sys.argv[2]
    package = sys.argv[3] if len(sys.argv) > 3 else 'voice-natural'
    here = os.path.dirname(os.path.abspath(__file__))
    script = sys.argv[4] if len(sys.argv) > 4 else os.path.join(here, 'voice.txt')
    # A blank line between the lines: the longer pause split.py cuts at.
    text = '\n\n'.join(l.split('|', 1)[1] for l in open(script, encoding='utf-8').read().splitlines() if l.strip())
    body = {'text': text, 'voice_id': voice, 'voice_package': package, 'language': 'en',
            'voice_settings': {'stability': 45, 'similarity_boost': 80, 'style': 25, 'speed': 1.05, 'use_speaker_boost': True}}
    status, job = call('POST', '/tts', key, body)
    print('job', job.get('id'), flush=True)
    while status == 202 or not job.get('audio_url'):
        time.sleep(5)
        status, job = call('GET', f'/tts?id={job["id"]}', key)
    print('audio', job['audio_url'], flush=True)
    # The CDN refuses Python's own user agent (403).
    with urllib.request.urlopen(urllib.request.Request(job['audio_url'], headers={'User-Agent': 'curl/8'}), timeout=120) as r:
        open(out, 'wb').write(r.read())
    print(out, len(text), 'characters; credits left', job.get('balance_after'))


if __name__ == '__main__':
    main()
