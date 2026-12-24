/** The project's own pages. Every link to them carries rel="noreferrer": they must not hear where this server is. */
export const sourceCode = 'https://github.com/keptbox/keptbox';

/** A page of the documentation, in the language of the app. */
export const docs = (language: string, path = '') => `https://keptbox.github.io/keptbox/${language === 'en' ? '' : `${language}/`}${path}`;
