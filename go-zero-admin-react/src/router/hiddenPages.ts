import { matchPath } from 'react-router-dom';
import type { pages } from './registry';

export const hiddenPageLinks: { name: keyof typeof pages; path: string; title: string; menuPath: string }[] = [];

export function hiddenPageForPath(path: string) {
  return hiddenPageLinks.find(page => {
    const match = matchPath({ path: page.path, end: true, caseSensitive: true }, path);
    return match && Object.values(match.params).every(value => value && /^[1-9]\d*$/.test(value));
  });
}
