import { api, type Node } from '#lib/api.ts';
import { session } from '#lib/session.svelte.ts';

const audioExt = /\.(mp3|flac|wav|ogg|oga|m4a|aac|opus|wma)$/i;

export function isAudio(n: Node): boolean {
	return n.kind === 'file' && ((n.mime ?? '').startsWith('audio/') || audioExt.test(n.name));
}

function remembered(key: string): string | null {
	try {
		return localStorage.getItem(key);
	} catch {
		return null;
	}
}

function remember(key: string, value: string) {
	try {
		localStorage.setItem(key, value);
	} catch {}
}

/**
 * The music player. It lives above the pages, so it keeps playing while the
 * person browses; a folder's audio files are its queue. The media session is
 * what makes the phone's notification panel, the lock screen and the
 * keyboard's media keys work.
 */
class Player {
	queue = $state<Node[]>([]);
	index = $state(-1);
	playing = $state(false);
	time = $state(0);
	duration = $state(0);
	barHeight = $state(0); // what the player takes off the bottom of the screen
	shuffle = $state(remembered('kept-shuffle') === 'true');
	loop = $state<'off' | 'all' | 'one'>(remembered('kept-loop') === 'all' ? 'all' : remembered('kept-loop') === 'one' ? 'one' : 'off');
	element: HTMLAudioElement | null = null;

	get current(): Node | undefined {
		return this.queue[this.index];
	}

	get url(): string {
		return this.current ? api.contentUrl(this.current.id) : '';
	}

	get hasNext() {
		return this.queue.length > 1 && (this.shuffle || this.loop === 'all' || this.index < this.queue.length - 1);
	}

	toggleShuffle() {
		this.shuffle = !this.shuffle;
		remember('kept-shuffle', String(this.shuffle));
	}

	/** Off, the whole queue, this song. */
	cycleLoop() {
		this.loop = this.loop === 'off' ? 'all' : this.loop === 'all' ? 'one' : 'off';
		remember('kept-loop', this.loop);
	}

	/** At the end of a song. */
	ended() {
		if (this.loop === 'one') {
			this.seek(0);
			this.element?.play().catch(() => {});
		} else if (this.hasNext) this.next();
		else this.playing = false;
	}

	/** Starts playing id, with the audio files of list as the queue. */
	play(list: Node[], id: string) {
		this.queue = list.filter(isAudio);
		this.index = this.queue.findIndex((n) => n.id === id);
	}

	toggle() {
		if (!this.element) return;
		if (this.element.paused) this.element.play().catch(() => {});
		else this.element.pause();
	}

	next() {
		if (!this.hasNext) return;
		if (this.shuffle) {
			const others = this.queue.length - 1;
			this.index = (this.index + 1 + Math.floor(Math.random() * others)) % this.queue.length; // never the same song
		} else this.index = (this.index + 1) % this.queue.length;
	}

	/** To the start of this song, or to the one before if it has barely begun. */
	previous() {
		if (this.time > 3 || this.index === 0) this.seek(0);
		else this.index--;
	}

	seek(seconds: number) {
		if (this.element) this.element.currentTime = seconds;
	}

	stop() {
		this.element?.pause();
		this.queue = [];
		this.index = -1;
		this.time = this.duration = 0;
	}
}

export const player = new Player();
session.onLeave(() => player.stop()); // their music does not go on for the next one (K1779)
