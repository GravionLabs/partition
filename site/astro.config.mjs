import { unified } from '@astrojs/markdown-remark';
import starlight from '@astrojs/starlight';
import helixStarlight from '@gravionlabs/helix-starlight';
import { defineConfig } from 'astro/config';
import starlightLinksValidator from 'starlight-links-validator';
import { groups } from './pages.mjs';
import { remarkBaseLinks } from './src/lib/base-links.mts';

// `/<repository>/` on GitHub Pages; the workflow sets SITE_BASE.
const base = process.env['SITE_BASE'] ?? '/';

// The picture of a shared link; previews need an absolute address. The owner uploads the same file as the
// social preview of the repository by hand (Settings > General), GitHub has no API for it.
const preview = 'https://gravionlabs.github.io/partition/social-preview.png';

export default defineConfig({
  base,
  // `guide.md` is built as `guide.html` and published as `/guide`.
  build: { format: 'preserve' },
  trailingSlash: 'never',
  // The development server may read the site and nothing else of the repository.
  vite: { server: { fs: { allow: ['.'] } } },
  // Adds `base` to the links of a page; Astro 7 needs the unified processor for remark plugins.
  markdown: { processor: unified({ remarkPlugins: [[remarkBaseLinks, { base }]] }) },
  integrations: [
    starlight({
      title: 'partition',
      description: 'partition is a software factory: ready GitHub issues become reviewed, merged code, with the coding agents of several machines.',
      head: [
        { tag: 'meta', attrs: { property: 'og:image', content: preview } },
        { tag: 'meta', attrs: { name: 'twitter:image', content: preview } },
      ],
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/GravionLabs/partition' }],
      sidebar: groups,
      // The hero of the theme has no place for a picture, the content of a page draws its diagrams, and the head
      // leads a slash-ended address on the 404 page.
      components: {
        Hero: './src/components/Hero.astro',
        MarkdownContent: './src/components/MarkdownContent.astro',
        Head: './src/components/Head.astro',
      },
      plugins: [
        helixStarlight({
          brand: '#8f1d55',
          logo: './src/assets/logo.svg',
          nav: [{ text: 'Docs', link: '/overview' }],
        }),
        // A link that leads nowhere fails the build. The home page keeps its trailing slash.
        starlightLinksValidator({ exclude: [base] }),
      ],
    }),
  ],
});
