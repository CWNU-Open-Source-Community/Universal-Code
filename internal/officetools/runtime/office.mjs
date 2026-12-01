import { readFile, copyFile, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

// The parent supplies a private directory containing one authorized input.
const require = createRequire(path.join(process.argv[2], 'package.json'));
const { createConverter } = await import(pathToFileURL(require.resolve('@deepseek-ai/libreoffice-kit')).href);
const request = JSON.parse(await readFile('request.json', 'utf8'));
const inputPath = path.resolve('input.' + request.input);
const outputPath = path.resolve('output.' + request.format);
const converter = await createConverter({
  timeoutMs: 90000,
  maxInputBytes: 32 * 1024 * 1024,
  maxOutputBytes: 32 * 1024 * 1024,
  maxUncompressedBytes: 256 * 1024 * 1024,
  resolveEnginePackage(name) {
    if (name === '@deepseek-ai/libreoffice-kit-wasm') return require.resolve(name + '/package.json');
    const err = new Error('Optional native Office engine is disabled');
    err.code = 'MODULE_NOT_FOUND';
    throw err;
  },
});
try {
  let result;
  if (request.action === 'render') {
    const outputDir = path.resolve('images');
    const worksheet = ['xlsx', 'ods', 'xls'].includes(request.input);
    const selection = worksheet
      ? { sheet: request.sheet || undefined, range: request.range || undefined }
      : { pages: [request.page || 1] };
    result = await converter.renderImages({ inputPath, outputDir, ...selection, dpi: 96, maxPages: 32 });
    const image = result.images[worksheet ? (request.page || 1) - 1 : 0];
    if (!image) throw new Error('Requested Office image is outside the rendered selection');
    await copyFile(path.resolve(outputDir, image.path), outputPath);
  } else if (request.action === 'recalculate') {
    result = await converter.recalculate({ inputPath, outputPath });
  } else {
    result = await converter.convert({ inputPath, outputPath, sheet: request.sheet || undefined });
  }
  await writeFile('result.json', JSON.stringify({ pageCount: result.pageCount || 0 }));
} finally {
  await converter.dispose();
}
