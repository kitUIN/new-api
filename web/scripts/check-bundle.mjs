/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import {readdirSync,readFileSync} from 'node:fs'
import {gzipSync} from 'node:zlib'

// Measure shipped JS rather than the compiler's pre-minification module sizes.
const html=readFileSync('dist/index.html','utf8')
const entries=[...html.matchAll(/<script\b[^>]*\bsrc=["']\/?(static\/js\/[^"']+\.js)["']/g)].map(match=>match[1])
if(!entries.length)throw new Error('No production entry scripts found')
function compressed(file){
 return gzipSync(readFileSync('dist/'+file),{level:6}).length
}
function budget(label,size,limit){
 if(size>limit) throw new Error(label+' exceeds gzip budget: '+size+' > '+limit)
}
const entrySize = [...new Set(entries)].reduce((total,file)=>total+compressed(file),0)
const chunks = readdirSync('dist/static/js/async').filter(file=>file.endsWith('.js'))
const sizes = chunks.map(file=>[file,compressed('static/js/async/'+file)])
console.log('JS gzip bytes, entry:',entrySize,'largest async:',Math.max(...sizes.map(([,size])=>size)))
budget('Entry scripts',entrySize,600000)
for(const [file,size] of sizes)budget(file,size,600000)
