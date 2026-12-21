import { CheckCircle2, CircleAlert, X } from 'lucide-react'
import { Button, Spinner } from '@ui'
import { bytes, platforms } from '../model'
import type { ReleaseRow } from './queue'

function RowStatus({ row }: { row: ReleaseRow }) {
  const { state, skip, issue, missing } = row
  if (skip) return <span className="matched"><CheckCircle2 size={15} aria-hidden />{state?.phase === 'done' ? '已发布' : '已在架，跳过'}</span>
  if (state?.phase === 'transfer' || state?.phase === 'verify') {
    return <span className="active"><Spinner />{state.phase === 'verify' ? '验证中' : '上传中'}</span>
  }
  const problem = issue || (state?.phase === 'failed' && state.reason)
  if (problem) return <span className="issue"><CircleAlert size={15} aria-hidden />{problem}</span>
  if (missing) return <span className="pending">{missing}</span>
  return <span className="matched"><CheckCircle2 size={15} aria-hidden />文件匹配</span>
}

export function BatchQueue({ rows, remove }: { rows: ReleaseRow[]; remove: (target: ReleaseRow['target']) => void }) {
  if (!rows.length) return null
  return (
    <ul className="batch-queue" aria-label="所选系统" aria-live="polite">
      {rows.map(row => {
        const { target, manifest, files, previous } = row
        const { name, ext } = platforms[target]
        const names = [files.installer?.name, files.manifest?.file.name].filter(Boolean)
        const types = [files.installer && ext, files.manifest && (ext + '.json')].filter(Boolean)
        return (
          <li key={target}>
            <div className="batch-system">
              <strong>{name}</strong>
              {previous?.live && manifest && !row.skip && previous.manifest.version !== manifest.version && <span>v{previous.manifest.version} → </span>}
              {manifest && <span>v{manifest.version}</span>}
              <small title={names.join('\n')}>{types.join(' + ')}{files.installer && ' · ' + bytes(files.installer.size)}</small>
            </div>
            <RowStatus row={row} />
            <Button className="icon-button" variant="ghost" aria-label={`移除 ${name} 文件`} onClick={() => remove(target)}>
              <X size={16} aria-hidden />
            </Button>
          </li>
        )
      })}
    </ul>
  )
}
