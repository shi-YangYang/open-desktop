import { Download, ExternalLink, FileJson, Fingerprint, Laptop, Monitor, Smartphone, TabletSmartphone, Upload, UploadCloud } from 'lucide-react'
import { Button, Status } from '@ui'
import { bytes, platforms, targets, when, type Manifest, type Overview, type Removal, type Target } from '../model'
import { releaseName } from './preflight'

const icons = {
  'darwin-arm64': Laptop,
  'windows-amd64': Monitor,
  'linux-amd64': Monitor,
  'android-arm64': Smartphone,
  ios: TabletSmartphone,
}

interface ReleaseProps {
  data: Overview
  publish: (target?: Target) => void
  withdraw: (action: Removal) => void
}

function Downloads({ manifest }: { manifest: Manifest }) {
  const { target, version, store, sha256, size } = manifest
  const base = '/v1/releases/' + target
  const filename = releaseName(target, version)
  const { name, ext } = platforms[target]
  return (
    <div className="release-links">
      {target === 'ios'
        ? <a href={store} target="_blank" rel="noreferrer"><ExternalLink size={15} aria-hidden />商店链接</a>
        : <a href={base + '/' + sha256} download={filename} title={filename} aria-label={`下载 ${name} 安装包`}>
            <Download size={15} aria-hidden />安装包 {ext}<small>{bytes(size)}</small>
          </a>}
      <a href={`${base}/${version}/manifest.json`} download={filename + '.json'}
        title={filename + '.json'} aria-label={`下载 ${name} 在线更新清单`}>
        <FileJson size={15} aria-hidden />在线更新清单 .json
      </a>
    </div>
  )
}

export function Releases({ data, publish, withdraw }: ReleaseProps) {
  return (
    <section className="card release-list" aria-labelledby="versions-title">
      <div className="section-head">
        <div>
          <h2 id="versions-title">平台版本</h2>
          <small>下载和在线更新共用安装包。</small>
        </div>
        <div className="release-tools">
          <a className="button outline" href="/download" target="_blank" rel="noreferrer">
            <ExternalLink size={15} aria-hidden />打开下载页
          </a>
          <Button variant="primary" onClick={() => publish()}><UploadCloud size={17} aria-hidden />批量更新</Button>
        </div>
      </div>
      <table className="release-table" aria-label="各系统发布版本">
        <thead>
          <tr><th>系统</th><th>最新版本</th><th>发布文件</th><th>状态</th><th>操作</th></tr>
        </thead>
        <tbody>
          {targets.map(target => {
            const { name, arch, ext } = platforms[target]
            const Icon = icons[target]
            const release = data.releases.find(r => r.manifest.target === target)
            const manifest = release?.manifest
            return (
              <tr key={target}>
                <th scope="row">
                  <div className="release-platform">
                    <span><Icon size={20} aria-hidden /></span>
                    <div>{name}<small>{arch}</small></div>
                  </div>
                </th>
                <td className="release-info">
                  {release ? <>
                    <strong>v{release.manifest.version}</strong>
                    <time dateTime={release.published}>{when(release.published)}</time>
                    {manifest?.notes && <details><summary>更新说明</summary><p>{manifest.notes}</p></details>}
                  </> : '—'}
                </td>
                <td className="release-files">
                  {release?.live ? <Downloads manifest={release.manifest} /> :
                    <small>{ext ? `安装包 ${ext} + 清单 ${ext}.json` : '仅需含商店链接的签名清单'}</small>}
                </td>
                <td className="release-state">
                  <Status tone={release?.live ? 'success' : 'neutral'}>
                    {release?.live ? '已发布' : release ? '已下架' : '未发布'}
                  </Status>
                </td>
                <td className="release-actions">
                  <div>
                    {release?.live && <Button variant="remove" aria-label={`下架 ${name} 版本`}
                      onClick={() => withdraw({ kind: 'withdraw', target, version: release.manifest.version })}>下架</Button>}
                    <Button className="release-upload" aria-label={`发布 ${name} 版本`} onClick={() => publish(target)}>
                      <Upload size={15} aria-hidden />{release?.live ? '发布新版' : '发布版本'}
                    </Button>
                  </div>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
      <small className="release-key"><Fingerprint size={15} aria-hidden />发布公钥指纹 <code>{data.keyID}</code></small>
    </section>
  )
}
