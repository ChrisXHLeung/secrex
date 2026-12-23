// Makes and reads tar.gz files byte by byte, so that CI checks can also use archives that no normal tool would make.
import { gunzipSync, gzipSync } from 'node:zlib';

const block = 512;
const padded = data => Buffer.concat([data, Buffer.alloc((block - (data.length % block)) % block)]);
const octal = (value, size) => `${value.toString(8).padStart(size - 1, '0')}\0`;

// One entry. The owner is never empty, because recipients must ignore it. change can alter the header.
export function entry(name, data = '', { type = '0', link = '', mode = 0o755, magic = 'ustar\x0000', change = () => {} } = {}) {
  const content = Buffer.from(data);
  const header = Buffer.alloc(block);
  for (const [offset, value] of [[0, name], [100, octal(mode, 8)], [108, octal(1000, 8)], [116, octal(1000, 8)],
    [124, octal(content.length, 12)], [136, octal(1, 12)], [148, ' '.repeat(8)], [156, type], [157, link], [257, magic],
    [265, 'owner'], [297, 'group']]) header.write(value, offset);
  change(header);
  const sum = header.reduce((total, byte) => total + byte, 0);
  header.write(`${sum.toString(8).padStart(6, '0')}\0 `, 148);
  return Buffer.concat([header, padded(content)]);
}

export const folder = name => entry(`${name}/`, '', { type: '5', mode: 0o777 });

// The extended header for the entry that follows it.
export function pax(records) {
  const lines = Object.entries(records).map(([key, value]) => {
    const rest = Buffer.byteLength(` ${key}=${value}\n`);
    let length = rest;
    while (length !== rest + String(length).length) length = rest + String(length).length;
    return `${length} ${key}=${value}\n`;
  });
  return entry('PaxHeaders/x', lines.join(''), { type: 'x' });
}

// An old GNU sparse file: 5 bytes of data at the start of a file of the given size.
export const gnuSparse = (name, size) => entry(name, 'first', {
  type: 'S', magic: 'ustar  \0',
  change: header => [[386, 0], [398, 5], [483, size]].forEach(([offset, value]) => header.write(octal(value, 12), offset)),
});

// The same as a PAX sparse file, version 1.0.
export const paxSparse = (name, size) => Buffer.concat([
  pax({ 'GNU.sparse.major': 1, 'GNU.sparse.minor': 0, 'GNU.sparse.name': name, 'GNU.sparse.realsize': size }),
  entry(name, Buffer.concat([padded(Buffer.from('1\n0\n5\n')), Buffer.from('first')])),
]);

export const end = Buffer.alloc(2 * block);
export const gzip = (...parts) => gzipSync(Buffer.concat(parts));
export const archive = (...entries) => gzip(...entries, end);

function readPax(content) {
  const records = {};
  for (let start = 0; start < content.length;) {
    const length = parseInt(content.toString('latin1', start, start + 20), 10);
    const [, key, value] = /^\d+ ([^=]+)=([\s\S]*)\n$/.exec(content.toString('utf8', start, start + length));
    records[key] = value;
    start += length;
  }
  return records;
}

// Reads an archive made by the CLI. Only what the CLI uses is supported.
export function readArchive(data) {
  const raw = gunzipSync(data);
  const entries = [];
  let records = {};
  for (let start = 0; raw[start] !== 0;) {
    const header = start;
    const text = (offset, size) => raw.toString('utf8', header + offset, header + offset + size).split('\0')[0];
    const number = (offset, size) => parseInt(text(offset, size).trim() || '0', 8);
    const size = number(124, 12);
    const type = text(156, 1);
    start += block + Math.ceil(size / block) * block;
    if (type === 'x') {
      records = readPax(raw.subarray(header + block, header + block + size));
      continue;
    }
    const prefix = text(345, 155);
    entries.push({
      path: records.path ?? (prefix && `${prefix}/`) + text(0, 100), type, size, mode: number(100, 8).toString(8),
      owner: [number(108, 8), number(116, 8), text(265, 32), text(297, 32)], time: number(136, 12), records: Object.keys(records),
    });
    records = {};
  }
  return { raw, entries };
}
