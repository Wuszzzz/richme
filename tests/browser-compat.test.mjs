import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {webcrypto} from 'node:crypto';

const source = readFileSync(new URL('../web/browser-compat.js', import.meta.url), 'utf8');
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

test('HTTP context without native randomUUID can create independent UUIDs', () => {
  const crypto = {getRandomValues: webcrypto.getRandomValues.bind(webcrypto)};
  const context = vm.createContext({crypto});
  vm.runInContext(source, context);
  const ids = Array.from({length: 256}, () => crypto.randomUUID());
  for (const id of ids) assert.match(id, uuid);
  assert.equal(new Set(ids).size, ids.length);
  vm.runInContext(source, context);
  assert.match(crypto.randomUUID(), uuid);
});

test('secure contexts keep their native UUID implementation', () => {
  const native = () => 'native-uuid';
  const crypto = {randomUUID: native};
  vm.runInNewContext(source, {crypto});
  assert.equal(crypto.randomUUID, native);
});

test('unsupported browsers never fall back to weak request IDs', () => {
  const crypto = {};
  vm.runInNewContext(source, {crypto});
  assert.throws(() => crypto.randomUUID(), /不支持安全随机数/);
});
