import { useEffect, useState } from 'react'
import { PickExecutable, PickIcon, Save } from '../wailsjs/go/main/App'
import './App.css'

const fieldNames = [
  'ProductName', 'FileDescription', 'CompanyName', 'FileVersion', 'ProductVersion',
  'OriginalFilename', 'InternalName', 'LegalCopyright', 'LegalTrademarks', 'Comments',
] as const
type FieldName = typeof fieldNames[number]
type Fields = Partial<Record<FieldName, string>>
const labels: Record<FieldName, string> = {
  ProductName: 'Product name', FileDescription: 'File description', CompanyName: 'Company name',
  FileVersion: 'File version', ProductVersion: 'Product version', OriginalFilename: 'Original filename',
  InternalName: 'Internal name', LegalCopyright: 'Legal copyright',
  LegalTrademarks: 'Legal trademarks', Comments: 'Comments',
}
const shortName = (path: string) => path.split(/[\\/]/).pop() || path

function App() {
  const [exe, setExe] = useState('')
  const [icon, setIcon] = useState('')
  const [fields, setFields] = useState<Fields>({ ProductName: '', FileDescription: '', FileVersion: '1.0.0' })
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(false)
  const [message, setMessage] = useState('')
  const [error, setError] = useState(false)

  useEffect(() => {
    if (!message || error) return
    const timeout = window.setTimeout(() => setMessage(''), 4000)
    return () => window.clearTimeout(timeout)
  }, [message, error])

  async function choose(kind: 'exe' | 'icon') {
    if (loading || busy) return
    setLoading(true)
    try {
      setMessage('')
      const path = kind === 'exe' ? await PickExecutable() : await PickIcon()
      if (path) {
        if (kind === 'exe') {
          setExe(path)
        }
        else setIcon(path)
      }
    } catch (e) { setError(true); setMessage(String(e)) }
    finally { setLoading(false) }
  }

  async function save() {
    if (!exe || !icon || loading) return
    setBusy(true)
    setMessage('')
    try {
      const output = await Save(exe, icon, fields as Record<string, string>)
      if (output) { setError(false); setMessage(`Updated executable: ${output}`) }
    } catch (e) { setError(true); setMessage(String(e)) }
    finally { setBusy(false) }
  }

  function add(name: FieldName) {
    setFields(current => ({ ...current, [name]: '' }))
  }
  function remove(name: FieldName) {
    setFields(current => { const next = { ...current }; delete next[name]; return next })
  }

  const selected = fieldNames.filter(name => Object.hasOwn(fields, name))
  const available = fieldNames.filter(name => !Object.hasOwn(fields, name))

  return (
    <div className="app-shell min-h-screen text-slate-100">
      <main className="main-content">
        <div className="section-heading"><span className="section-index">01 /</span><h2>Source files</h2><span className="heading-line" /></div>
        <div className="file-grid">
          <button className={'file-card ' + (exe ? 'selected' : '')} onClick={() => choose('exe')} type="button">
            <span className="file-icon exe-icon">▣</span><span className="file-content"><span className="file-kicker">SOURCE EXECUTABLE · .EXE</span>
              <strong>{exe ? shortName(exe) : 'Choose an executable'}</strong>
              <small title={exe}>{exe || 'Windows PE file · unsigned only'}</small></span>
            <span className="card-action">{exe ? 'Change ↗' : 'Browse ↗'}</span>
          </button>
          <button className={'file-card ' + (icon ? 'selected' : '')} onClick={() => choose('icon')} type="button">
            <span className="file-icon ico-icon">◈</span><span className="file-content"><span className="file-kicker">NEW ICON · .ICO</span>
              <strong>{icon ? shortName(icon) : 'Choose an icon'}</strong>
              <small title={icon}>{icon || 'Multi-resolution Windows icon'}</small></span>
            <span className="card-action">{icon ? 'Change ↗' : 'Browse ↗'}</span>
          </button>
        </div>
        <div className="section-heading details-heading"><span className="section-index">02 /</span><h2>Version details</h2><span className="heading-line" /><span className="field-count">{selected.length} / {fieldNames.length} FIELDS</span></div>
        <div className={'editor-grid ' + (selected.length ? '' : 'editor-grid-empty')}>
          <aside className="field-sidebar">
            <div className="panel-title">AVAILABLE FIELDS <span>＋</span></div>
            <p>Choose the fields to write to the selected executable. Previous icon and version information is replaced, not inherited.</p>
            <div className="available-list">{available.length ? available.map(name =>
              <button key={name} className="add-field" onClick={() => add(name)} type="button"><span className="plus">＋</span>{labels[name]}<span className="add-chevron">→</span></button>
            ) : <div className="empty-sidebar">All fields added ✓</div>}</div>
          </aside>
          {selected.length > 0 && <section className="field-panel">
            <div className="panel-title">EXECUTABLE INFORMATION <span className="panel-count">{selected.length} ACTIVE</span></div>
            <div className="fields-list">
              {selected.map(name =>
                <div key={name} className="field-row">
                  <div className="field-label"><label htmlFor={name}>{labels[name]}</label><span>{name}</span></div>
                  {name === 'Comments' ?
                    <textarea id={name} value={fields[name]} placeholder="Add a note..." onChange={e => setFields(current => ({ ...current, [name]: e.target.value }))} rows={2} /> :
                    <input id={name} value={fields[name]} placeholder={name.endsWith('Version') ? '1.0.0' : `Enter ${labels[name].toLowerCase()}`} onChange={e => setFields(current => ({ ...current, [name]: e.target.value }))} />}
                  <button className="remove-field" aria-label={`Remove ${labels[name]}`} title={`Remove ${labels[name]}`} onClick={() => remove(name)} type="button">×</button>
                </div>
              )}
            </div>
          </section>}
        </div>
        <div className="export-bar">
          <div className="export-info"><span className="export-icon">↗</span><span><strong>Update the selected executable</strong><small>Replaces its icon and version details. Other resources are preserved; no new copy is created.</small></span></div>
          <button className="save-button" type="button" disabled={!exe || !icon || busy || loading} onClick={save} aria-live="polite">
            {busy ? <>Updating <span className="saving-spinner" aria-hidden="true" /></> : <>Update executable <span aria-hidden="true">↗</span></>}
          </button>
        </div>
        {message && <div role="status" className={'feedback ' + (error ? 'feedback-error' : 'feedback-success')}>{message}</div>}
      </main>
    </div>
  )
}
export default App
