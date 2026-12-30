import {build} from 'esbuild';
import {fileURLToPath} from 'node:url';
const dir=fileURLToPath(new URL('./',import.meta.url));
const result=await build({absWorkingDir:dir,entryPoints:['entry.tsx'],bundle:true,minify:true,
  banner:{js:'/*! RelayIM · See THIRD_PARTY_NOTICES.txt for Arc Pro and open-source licenses. */',
          css:'/*! RelayIM · See THIRD_PARTY_NOTICES.txt for Arc Pro and open-source licenses. */'},
  legalComments:'inline',charset:'utf8',jsx:'automatic',format:'esm',target:['es2022'],outfile:'../ui.js',
  define:{'process.env.NODE_ENV':'"production"'},metafile:true,external:['/coast.jpg','/shoreline.svg','/portraits.jpg']});
for(const [file,info] of Object.entries(result.metafile.outputs)){
  console.log(file,info.bytes,'bytes');
  for(const [name,data] of Object.entries(info.inputs))if(!name.includes('node_modules'))console.log(name, data.bytesInOutput);
}
// Keep the notices for open source runtime dependencies with the UI bundle.
const {readFile,writeFile,readdir}=await import('node:fs/promises');
const deps=new Set();
for(const output of Object.values(result.metafile.outputs)){
  for(const [path,meta] of Object.entries(output.inputs)){
    const match=path.match(/^node_modules\/((?:@[^/]+\/)?[^/]+)\//);
    if(match && meta.bytesInOutput)deps.add(match[1]);
  }
}
const notices=[
  (await readFile(dir+'ARC-PRO.txt','utf8')).trim(),
  'Arc free components and adaptations (https://github.com/kuratlielia/uiarc)\n'+(await readFile(dir+'ARC-MIT.txt','utf8')).trim(),
  'Unicode Emoji and CLDR 46.1 Chinese annotations (adapted)\n'+(await readFile(dir+'UNICODE-LICENSE.txt','utf8')).trim()];
for(const name of [...deps].sort()){
  const path=dir+'node_modules/'+name+'/';
  const manifest=JSON.parse(await readFile(path+'package.json','utf8'));
  const license=(await readdir(path)).find(file=>/^licen[cs]e(?:\..+)?$/i.test(file));
  if(!license)throw Error('No license in '+name);
  const text=await readFile(path+license,'utf8');
  notices.push(name+' '+manifest.version+'\n'+text.trim());
}
await writeFile(dir+'../THIRD_PARTY_NOTICES.txt',notices.join('\n\n----------------------------------------\n\n')+'\n');
console.log('Third-party notices:',notices.length);
