// node client.mjs base path MiB repeats fetch|http|fetch-chunked|http-chunked
import http from 'node:http';
const [, , base, path, mb, n, kind] = process.argv;
const got = {}, data = Buffer.alloc(mb * 1048576, 'x'), chunked = kind.endsWith('-chunked');
const agent = new http.Agent({ keepAlive: true });
const ask = (method, url, headers, body) => new Promise(end => {
  let first = true;
  const say = k => { if (first) end(k); first = false; }; // what came first counts
  const r = http.request(url, { method, headers, agent }, res => {
    let b = ''; res.on('data', d => b += d).on('end', () => say(res.statusCode + ' ' + b.slice(0, 40))).on('error', e => say('ERROR ' + e.code));
  });
  r.on('error', e => say('ERROR ' + e.code));
  for (let i = 0; body && i < body.length; i += 65536) r.write(body.subarray(i, i + 65536));
  r.end();
});
for (let i = 0; i < +n; i++) {
  let k;
  if (kind.startsWith('fetch')) {
    let body = new FormData(); body.append('file', new Blob([data]), 'big.bin');
    if (chunked) body = new Blob([data]).stream();
    try { const r = await fetch(base + path, { method: 'POST', body, duplex: 'half' }); k = r.status + ' ' + (await r.text()).slice(0, 40); }
    catch (e) { k = 'ERROR ' + (e.cause?.code || e.message); }
    try { const r = await fetch(base + '/next'); await r.text(); k += ' +' + r.status; } catch (e) { k += ' +ERROR ' + e.cause?.code; }
  } else {
    k = await ask('POST', base + path, chunked ? {} : { 'Content-Length': data.length }, data);
    k += ' +' + (await ask('GET', base + '/next', {})).replace(' next', '');
  }
  got[k] = (got[k] || 0) + 1;
}
console.log(JSON.stringify(got)); process.exit(0);
