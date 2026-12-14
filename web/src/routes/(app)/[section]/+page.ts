import { error } from '@sveltejs/kit';
import { sectionFor } from '#lib/nav.ts';

export function load({ params }) {
	const section = sectionFor('/' + params.section);
	if (!section || section.href === '/' || section.href === '/trash' || section.href === '/links') error(404, 'Page not found');
	return { href: section.href };
}
