import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * A picture of the web app in public/pictures/ (pictures.mjs), with its size. It
 * fails the build when the picture is missing. The build runs in site/.
 */
export function picture(name: string, base: string) {
  const data = readFileSync(join(process.cwd(), 'public/pictures', name));
  return {
    src: `${base.replace(/\/$/, '')}/pictures/${name}`,
    width: data.readUInt32BE(16),
    height: data.readUInt32BE(20),
  };
}
