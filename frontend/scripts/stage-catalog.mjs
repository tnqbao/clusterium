import { readFile, writeFile } from 'node:fs/promises';

const manifest = JSON.parse(await readFile(new URL('../../backend/assets/manifest.json', import.meta.url)));
const catalog = manifest.filter((item) => item.component_type).flatMap((item) => {
  const common = { id: item.id, category: item.component_category, type: item.component_type };
  return [
    { ...common, key: item.id, title: item.variant.replaceAll('-', ' ') },
    ...(item.products ?? []).filter((product) => product.accent || product.trim).map((product) => ({
      ...common,
      key: item.id + '-' + product.id,
      title: product.id + ' · ' + item.variant.replaceAll('-', ' '),
      product: product.id,
      accent: product.accent,
      trim: product.trim,
    })),
  ];
});
if (!catalog.length || catalog.length > 120) throw new Error('Invalid preview catalog size');
await writeFile(new URL('../out/catalog.json', import.meta.url), JSON.stringify(catalog));
