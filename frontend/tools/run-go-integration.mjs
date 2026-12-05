// Runs the actual Go API with an isolated, explicitly fake MCP provider.
// It never loads backend/.env or calls a live payment service.
import {createServer} from 'node:http';
import {spawn} from 'node:child_process';
import {mkdir, mkdtemp, writeFile, access} from 'node:fs/promises';
import {resolve, join} from 'node:path';
import {fileURLToPath} from 'node:url';
import {once} from 'node:events';
import {randomBytes} from 'node:crypto';

const frontend = fileURLToPath(new URL('../', import.meta.url));
const backend = resolve(process.env.SOBERU_BACKEND_DIR || join(frontend, '../backend'));
await access(join(backend, 'cmd/app/main.go')).catch(() => {
  throw new Error('Set SOBERU_BACKEND_DIR to the existing Go backend directory (containing go.mod and cmd/app).');
});
const artifacts = join(frontend, '.integration');
await mkdir(artifacts, {recursive: true});
const runDir = await mkdtemp(join(artifacts, 'run-'));
const executable = join(runDir, process.platform === 'win32' ? 'api.exe' : 'api');
const catalogPath = join(runDir, 'catalog.json');
const baseCatalog = {'gifts-demo': [
  {sku:'tea-set', title:'Набор чая', unit_price_minor:225000, stock:20},
  {sku:'card', title:'Открытка', unit_price_minor:20000, stock:100},
  {sku:'coffee-set', title:'Кофейный набор', unit_price_minor:230000, stock:10},
], 'craft-demo': [{sku:'clay-kit', title:'Набор для лепки', unit_price_minor:160000, stock:15}]};
let scenario = 'pending', creates = 0, gets = 0, toolsListed = 0;
const payments = new Map();
const writeCatalog = (changed = false) => writeFile(catalogPath, JSON.stringify(changed ? {
  ...baseCatalog,
  'gifts-demo': baseCatalog['gifts-demo'].map(p => ({...p, stock:p.sku === 'coffee-set' ? 10 : 0})),
} : baseCatalog));
await writeCatalog();

const fixture = createServer(async (req, res) => {
  const json = (body, status = 200) => {
    res.writeHead(status, {'Content-Type':'application/json'});
    res.end(JSON.stringify(body));
  };
  try {
    let raw = '';
    for await (const chunk of req) raw += chunk;
    const body = raw ? JSON.parse(raw) : {};
    if (req.url === '/control' && req.method === 'POST') {
      if (body.reset) {creates = 0; gets = 0; payments.clear(); scenario = 'pending'; await writeCatalog();}
      if (body.changed) await writeCatalog(true);
      if (body.scenario) scenario = body.scenario;
      if (body.status) for (const payment of payments.values()) payment.status = body.status;
      if (body.mismatch !== undefined) for (const payment of payments.values()) payment.amount.currency = body.mismatch ? 'USD' : 'RUB';
      json({fixture:true}); return;
    }
    if (req.url === '/stats') {json({creates, gets, toolsListed, fixture:true}); return;}
    if (req.url !== '/mcp' || req.headers.authorization !== 'Bearer local-integration-fixture') {
      json({error:'Local MCP fixture only'}, 404); return;
    }
    const reply = result => json({jsonrpc:'2.0', id:body.id, result});
    switch (body.method) {
      case 'initialize': reply({protocolVersion:'2025-03-26', capabilities:{}, serverInfo:{name:'LOCAL MCP FIXTURE — NO REAL PAYMENTS', version:'1'}}); return;
      case 'notifications/initialized': res.writeHead(204); res.end(); return;
      case 'tools/list':
        toolsListed++;
        reply({tools:[
          {name:'create_payment', inputSchema:{type:'object', properties:{amount:{type:'object'},description:{type:'string'}},required:['amount']}},
          {name:'get_payment', inputSchema:{type:'object', properties:{id:{type:'string'}},required:['id']}},
        ]}); return;
      case 'tools/call': {
        const {name, arguments:args} = body.params;
        if (name === 'create_payment') {
          creates++;
          if (scenario === 'unknown') {reply({isError:true,content:[{type:'text',text:'Local fixture: outcome not established'}]});return;}
          const payment = {id:`fixture-payment-${creates}`, status:'pending', amount:args.amount, confirmation_url:'https://example.test/local-payment-fixture'};
          payments.set(payment.id, payment);
          reply({structuredContent:payment}); return;
        }
        if (name === 'get_payment') {gets++;reply({structuredContent:payments.get(args.id)});return;}
      }
    }
    json({error:'Unsupported fixture operation'}, 400);
  } catch {json({error:'Fixture failure'}, 500);}
});

function start(command, args, options) {
  const child = spawn(command, args, {windowsHide:true, stdio:'inherit', ...options});
  const done = new Promise((resolveExit, reject) => {
    child.once('error', reject);
    child.once('exit', code => resolveExit(code ?? 1));
  });
  return {child, done};
}
let api, tests;
try {
  console.log('Building actual Go API; MCP and LLM are LOCAL FIXTURES. No live payments.');
  const build = start('go', ['build', '-o', executable, './cmd/app'], {
    cwd:backend, env:{...process.env, GOCACHE:join(artifacts, 'go-cache')},
  });
  if (await build.done !== 0) throw new Error('Go API build failed');
  fixture.listen(0, '127.0.0.1'); await once(fixture, 'listening');
  const fixtureURL = `http://127.0.0.1:${fixture.address().port}`;
  const reserve = createServer(); reserve.listen(0, '127.0.0.1'); await once(reserve, 'listening');
  const apiPort = reserve.address().port;
  await new Promise(resolveClose => reserve.close(resolveClose));
  const apiURL = `http://127.0.0.1:${apiPort}`;
  api = start(executable, [], {cwd:runDir, env:{
    ...process.env, APP_ADDR:`127.0.0.1:${apiPort}`, LLM_MODE:'demo',
    LLM_BASE_URL:'http://127.0.0.1:1', LLM_API_KEY:'', LLM_MODEL:'local-fixture',
    YOOKASSA_MCP_URL:`${fixtureURL}/mcp`, YOOKASSA_MCP_TOKEN:'local-integration-fixture',
    CRAFT_MCP_URL:`${fixtureURL}/mcp`, CRAFT_MCP_TOKEN:'local-integration-fixture',
    CATALOG_PATH:catalogPath, STATE_PATH:join(runDir, 'state.json'),
    DATABASE_URL:process.env.SOBERU_TEST_DATABASE_URL || '',
    ADMIN_TOKEN:'local-cabinet-fixture', PAYMENT_ENCRYPTION_KEY:randomBytes(32).toString('base64'),
    ONBOARDING_MCP_URL:fixtureURL + "/mcp",
  }});
  let ready = false;
  for (let attempt = 0; attempt < 100; attempt++) {
    if (api.child.exitCode !== null) throw new Error('Go API exited before readiness');
    try {const response = await fetch(`${apiURL}/api/v1/stores/gifts-demo/checkouts/readiness`);if(response.status === 401){ready = true; break;}} catch {}
    await new Promise(r => setTimeout(r, 100));
  }
  if (!ready) throw new Error('Go API did not become ready');
  tests = start(process.execPath, ['node_modules/@playwright/test/cli.js','test','--config','playwright.go.config.ts'], {
    cwd:frontend, env:{...process.env, API_PROXY_TARGET:apiURL, SOBERU_MCP_FIXTURE_URL:fixtureURL},
  });
  process.exitCode = await tests.done;
} finally {
  if (tests && tests.child.exitCode === null) tests.child.kill();
  if (api && api.child.exitCode === null) {api.child.kill(); await api.done;}
  fixture.closeAllConnections();
  if (fixture.listening) await new Promise(resolveClose => fixture.close(resolveClose));
}
