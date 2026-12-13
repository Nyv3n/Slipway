// Slipway's name and logo: a package cube in the kit's icon style (24 x 24, outline). The shell draws it
// and the favicon in index.html is the same drawing.
import type { IconEntry } from '@webmcp-kit/ui';

export const productName = 'Slipway';

export const logo: IconEntry = [
  ['path', { d: 'M12 3 20 7.5v9L12 21l-8-4.5v-9z' }],
  ['path', { d: 'M12 12 20 7.5' }],
  ['path', { d: 'M12 12 4 7.5' }],
  ['path', { d: 'M12 12v9' }],
];
