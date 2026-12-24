import { Archive, Clock, FileText, Film, HardDrive, Heart, History, Image, Link2, Lock, Music, Trash2, Users } from '@lucide/svelte';
import type { Component } from 'svelte';

export type Section = {
	href: string;
	label: string;
	icon: Component;
	empty: { title: string; body: string };
};

export const sections: Section[] = [
	{
		href: '/',
		label: 'My files',
		icon: HardDrive,
		empty: {
			title: 'This folder is empty',
			body: 'Uploads arrive in the next release. Files you add will stay on your server as regular files you can always reach.'
		}
	},
	{
		href: '/shared',
		label: 'Shared with me',
		icon: Users,
		empty: { title: 'Nothing shared yet', body: 'Files and folders other people on this server share with you show up here.' }
	},
	{
		href: '/links',
		label: 'Shared links',
		icon: Link2,
		empty: { title: 'No shared links', body: 'Right-click a file or folder and choose “Share link…” to send it to anyone.' }
	},
	{
		href: '/recent',
		label: 'Recent',
		icon: Clock,
		empty: { title: 'No recent files', body: 'Coming soon: files you open or change will be listed here.' }
	},
	{
		href: '/favorites',
		label: 'Favorites',
		icon: Heart,
		empty: { title: 'No favorites yet', body: 'Mark files and folders with a heart to find them here.' }
	},
	{
		href: '/vault',
		label: 'Vault',
		icon: Lock,
		empty: {
			title: 'Your vault is not set up',
			body: 'Coming in a later release: files in the vault are encrypted on your device before upload, so not even the server admin can read them.'
		}
	},
	{
		// Folders as they were at a date, to look at and bring back from (K1137).
		href: '/rewind',
		label: 'Rewind',
		icon: History,
		empty: { title: 'Nothing here then', body: 'This folder held nothing at that date.' }
	},
	{
		href: '/trash',
		label: 'Trash',
		icon: Trash2,
		empty: { title: 'Trash is empty', body: 'Deleted files stay here until you remove them for good.' }
	}
];

/** Files by what they are, wherever they are. `kind` is the server's category; media is photos and videos
 *  together, the side menu's one Photos (K1311): its Photos, Videos and the Map are tabs on that page. */
export const fileTypes: { kind: string; label: string; icon: Component; side?: false }[] = [
	{ kind: 'media', label: 'Photos', icon: Image },
	{ kind: 'images', label: 'Photos', icon: Image, side: false },
	{ kind: 'videos', label: 'Videos', icon: Film, side: false },
	{ kind: 'audio', label: 'Audio and music', icon: Music },
	{ kind: 'documents', label: 'Documents', icon: FileText },
	{ kind: 'archives', label: 'Archives', icon: Archive }
];

/** What one file is, to choose from: media is none of its own, and as a second Photos it matched no file. */
export const fileKinds = fileTypes.filter((f) => f.kind !== 'media');

export function sectionFor(pathname: string): Section | undefined {
	return sections.find((s) => s.href === pathname);
}
