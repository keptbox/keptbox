// The kinds of files an upload link takes (ADR 0112): photos and videos, music, documents, or the endings of names. The server
// decides by the name and by what is in the file; here they are only said, typed and offered to the browser.
import { t } from '#lib/i18n/index.svelte.ts';

export type FileKinds = string[] | null; // null: every kind

// Browsers know images, films and sounds by a word of their own; phones miss some of the last without the endings.
const accept: Record<string, string> = {
	media: 'image/*,video/*',
	audio: 'audio/*,.mp3,.m4a,.m4b,.aac,.flac,.wav,.ogg,.oga,.opus,.wma,.aif,.aiff,.mid,.midi,.amr',
	documents: '.pdf,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.pps,.ppsx,.odt,.ods,.odp,.rtf,.txt,.md,.csv,.tsv,.epub,.pages,.numbers,.key',
};

/** "Photos and videos", "PDF", "ZIP, STL". */
export function sayKinds(kinds: FileKinds): string {
	if (!kinds?.length) return t('All files');
	const groups: Record<string, string> = { media: t('Photos and videos'), audio: t('Audio and music'), documents: t('Documents') };
	return kinds.map((k) => groups[k] ?? k.slice(1).toUpperCase()).join(', ');
}

/** For the browser's own window for choosing files: it shows these first. */
export function acceptOf(kinds: FileKinds): string | undefined {
	return kinds?.length ? kinds.map((k) => accept[k] ?? k).join(',') : undefined;
}
