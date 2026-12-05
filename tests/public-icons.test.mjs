import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {createHash} from 'node:crypto';
import vm from 'node:vm';

const catalog=JSON.parse(readFileSync(new URL('../web/assets/pixiu/icons.json',import.meta.url),'utf8'));

test('public account markers ship as local SVG sources with matching content hashes',()=>{
 assert.ok(catalog.icons.length>0);
 for(const entry of catalog.icons){
  assert.equal(entry.extension,'svg');
  assert.match(entry.url,/^\/assets\/pixiu\/account-icons\/[A-Za-z0-9]+\.svg$/);
  const source=readFileSync(new URL('../web'+entry.url,import.meta.url),'utf8');
  assert.match(source,/^<svg\s/);
  assert.doesNotMatch(source,/<(?:script|image|foreignObject)\b|\b(?:href|onload|onclick)\s*=/i);
  assert.equal(createHash('sha256').update(source).digest('hex'),entry.sha256);
 }
 for(const path of Object.values(catalog.type_icons)){
  assert.match(path,/^\/assets\/pixiu\/account-types\/[A-Za-z0-9]+\.svg$/);
  assert.match(readFileSync(new URL('../web'+path,import.meta.url),'utf8'),/^<svg\s/);
 }
});

test('the account picker resolves legacy icon IDs to public SVGs and keeps its type fallback',async()=>{
 const chosen=catalog.icons[0];
 const state={refs:{Account:[{AccountID:'account',AccountTypeID:2,AccountIcon:chosen.id}]}};
 const context=vm.createContext({state,fetch:async path=>{
  assert.equal(path,'/assets/pixiu/icons.json');return {ok:true,json:async()=>structuredClone(catalog)};
 }});
 vm.runInContext(readFileSync(new URL('../web/bank-icons.js',import.meta.url),'utf8'),context);
 await context.loadAccountIconLibrary();
 assert.equal(context.accountIconURL('account'),chosen.url);
 state.refs.Account[0].AccountIcon='unknown-private-icon';
 assert.equal(context.accountIconURL('account'),catalog.type_icons['2']);
});
