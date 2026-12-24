import { expect, test } from '@playwright/test';
import { preserveLineEndings } from '../src/lib/text-editor.ts';

test.describe('line ending preservation', () => {
	test('keeps unchanged mixed endings around inserted or removed lines', () => {
		const original = 'start\r\nedit\r\nkeep\nlast\r';
		expect(preserveLineEndings(original, 'start\nadded\nchanged\nkeep\nlast\n'))
			.toBe('start\r\nadded\r\nchanged\r\nkeep\nlast\r');
		expect(preserveLineEndings(original, 'start\nkeep\nlast\n'))
			.toBe('start\r\nkeep\nlast\r');
	});
});
