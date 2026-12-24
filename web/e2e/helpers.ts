import { expect, test, type APIRequestContext } from '@playwright/test';

/** Signs in. The server takes ten sign-ins a minute for one account from one place, and the tests are all in one: a test that comes
    after many others waits its turn. */
export async function signedIn(request: APIRequestContext, account: { username: string; password: string }, headers?: Record<string, string>) {
	const login = () => request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password }, headers });
	let answer = await login();
	if (answer.status() === 429) test.setTimeout(test.info().timeout + 70_000);
	for (const until = Date.now() + 65_000; answer.status() === 429 && Date.now() < until; answer = await login()) await new Promise((r) => setTimeout(r, 3000));
	expect(answer.status()).toBe(200);
	return answer;
}

// The smallest PDF with real text in a font it does not embed, on n pages.
export function pdf(pages: number): Buffer {
	const objects: string[] = ['<< /Type /Catalog /Pages 2 0 R >>'];
	const kids = Array.from({ length: pages }, (_, i) => `${3 + i * 2} 0 R`).join(' ');
	objects.push(`<< /Type /Pages /Count ${pages} /Kids [${kids}] >>`);
	for (let i = 0; i < pages; i++) {
		objects.push(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Contents ${4 + i * 2} 0 R /Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >> >>`);
		const text = `BT /F1 40 Tf 20 200 Td (Page ${i + 1}) Tj ET`;
		objects.push(`<< /Length ${text.length} >>\nstream\n${text}\nendstream`);
	}
	let out = '%PDF-1.4\n';
	const offsets = objects.map((o, i) => {
		const at = out.length;
		out += `${i + 1} 0 obj\n${o}\nendobj\n`;
		return at;
	});
	const xref = out.length;
	out += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${offsets.map((o) => `${String(o).padStart(10, '0')} 00000 n \n`).join('')}`;
	out += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`;
	return Buffer.from(out, 'latin1');
}
