import { Fingerprint, Laptop, Monitor, Smartphone, TabletSmartphone } from 'lucide-react'
import { bytes, platforms, when, type Overview, type Removal, type Target } from '../model'
import { Button, Status } from '../ui'

const icons = {
  'darwin-arm64': Laptop,
  'darwin-amd64': Laptop,
  'windows-amd64': Monitor,
  'android-arm64': Smartphone,
  ios: TabletSmartphone,
}

interface ReleaseProps {
  data: Overview
  withdraw: (action: Removal) => void
}

export function Releases({ data, withdraw }: ReleaseProps) {
  return (
    <section className="card records">
      <div className="section-head">
        <h2>平台版本</h2>
        <small><Fingerprint size={16} aria-hidden />发布公钥指纹 <code>{data.keyID}</code></small>
      </div>
      <table className="release-table" aria-label="平台版本">
        <thead>
          <tr><th>平台</th><th>最新版本</th><th>发布时间</th><th>状态</th><th>操作</th></tr>
        </thead>
        <tbody>
          {(Object.keys(platforms) as Target[]).map(target => {
            const { name, arch } = platforms[target]
            const Icon = icons[target]
            const release = data.releases.find(r => r.manifest.target === target)
            const manifest = release?.manifest
            return (
              <tr key={target}>
                <th scope="row">
                  <div className="platform">
                    <span><Icon size={20} aria-hidden /></span>
                    <div>{name}<small>{arch}</small></div>
                  </div>
                </th>
                <td data-title="最新版本">
                  {manifest ? <>
                    <strong>v{manifest.version}</strong>
                    {manifest.size > 0 && <small>{bytes(manifest.size)}</small>}
                    {manifest.notes && <p className="release-notes">{manifest.notes}</p>}
                  </> : '—'}
                </td>
                <td data-title="发布时间">
                  {release ? <time dateTime={release.published}>{when(release.published)}</time> : '—'}
                </td>
                <td>
                  <Status tone={release?.live ? 'success' : 'neutral'}>
                    {release?.live ? '已发布' : release ? '已下架' : '未发布'}
                  </Status>
                </td>
                <td>
                  {release?.live && <Button
                    variant="remove"
                    onClick={() => withdraw({ kind: 'withdraw', target, version: release.manifest.version })}
                  >下架</Button>}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </section>
  )
}
