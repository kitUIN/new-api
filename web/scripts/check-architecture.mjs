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
import { readdirSync, readFileSync } from 'node:fs'
import {posix as path} from 'node:path'
import ts from 'typescript'

// Only synchronous runtime imports create initialization cycles. Ignore test
// entries and type-only imports, including inline "type" specifiers.
const files = readdirSync('src',{recursive:true})
  .map(name=>name.replaceAll('\\','/'))
  .filter(name=>/\.tsx?$/.test(name) && !/\.(test|spec|gen|d)\.tsx?$/.test(name))
const modules = new Map()
for(const file of files){
  const id = file.replace(/\.tsx?$/, '')
  if(modules.has(id)) throw new Error('Ambiguous module: '+id)
  modules.set(id,file)
}

function resolveImport(from,node){
  if(!(ts.isImportDeclaration(node)||ts.isExportDeclaration(node))||!node.moduleSpecifier) return
  const clause = node.importClause
  const elements = clause?.namedBindings?.elements ?? node.exportClause?.elements
  if(node.isTypeOnly || clause?.isTypeOnly || (!clause?.name && elements?.length && elements.every(entry=>entry.isTypeOnly)))return
  const spec = node.moduleSpecifier.text.replace(/\.tsx?$/, '')
  if(!spec.startsWith('@/')&&!spec.startsWith('.'))return
  const id = spec.startsWith('@/') ? spec.slice(2) : path.join(path.dirname(from),spec)
  return modules.get(id)??modules.get(id+'/index')
}

const visited = new Set()
const active = []
function check(file){
  if(active.includes(file)){
    throw new Error('Circular dependency: '+[...active.slice(active.indexOf(file)),file].join(' -> '))
  }
  if(visited.has(file)) return
  active.push(file)
  const ast = ts.createSourceFile(file, readFileSync('src/'+file,'utf8'),ts.ScriptTarget.Latest)
  for(const node of ast.statements){
    const dependency = resolveImport(file,node)
    if(dependency)check(dependency)
  }
  active.pop()
  visited.add(file)
}
files.forEach(check)
console.log('Checked',visited.size,'frontend modules for circular dependencies.')
