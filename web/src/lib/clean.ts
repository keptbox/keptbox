import { Images, ScanEye, Smartphone } from '@lucide/svelte';

/** The lists of photos to clean up (ADR 0068). */
export const cleanKinds = [
	{ kind: 'similar', label: 'Similar photos', count: '{n} groups · {size} without the best of each', icon: Images },
	{ kind: 'blurred', label: 'Blurred photos', count: '{n} photos · {size}', icon: ScanEye },
	{ kind: 'screenshots', label: 'Screenshots', count: '{n} photos · {size}', icon: Smartphone }
] as const;
export type CleanKind = (typeof cleanKinds)[number]['kind'];
