import React, { useState, useMemo, useEffect } from 'react'
import FlightMap from './components/FlightMap.jsx'
import { useFlightData } from './hooks/useFlightData.js'
import { countryFlag } from './utils/countryFlag.js'

// ── Boot screen ──────────────────────────────────────────────────────────────

const BOOT_LINES = [
  'INITIALIZING FLIGHT MONITOR v1.0...',
  'LOADING GEOSPATIAL SUBSYSTEM...',
  'CONNECTING TO DATA SOURCE...',
]

function BootScreen({ status, countdown }) {
  const [step, setStep] = useState(0)

  useEffect(() => {
    if (step >= BOOT_LINES.length) return
    const t = setTimeout(() => setStep(s => s + 1), 500)
    return () => clearTimeout(t)
  }, [step])

  return (
    <div className="boot-screen">
      {BOOT_LINES.slice(0, step).map((line, i) => (
        <div key={i} className="boot-line">{line}</div>
      ))}
      {step >= BOOT_LINES.length && (
        <div className="boot-line">
          <span className="boot-cursor">█</span>
          {status === 'RECONNECTING' && countdown != null && (
            <span className="boot-retry"> RETRYING IN {countdown}s...</span>
          )}
        </div>
      )}
    </div>
  )
}

// ── Formatters ──────────────────────────────────────────────────────────────

function fmtTime(date) {
  if (!date) return '--:--:--'
  return date.toLocaleTimeString('en-GB', { hour12: false })
}

function fmtAlt(m) {
  if (m == null) return 'N/A'
  return `${Math.round(m).toLocaleString()} m`
}

function fmtSpeed(ms) {
  if (ms == null) return 'N/A'
  return `${Math.round(ms * 3.6)} km/h`
}

function fmtHeading(deg) {
  if (deg == null) return 'N/A'
  const dirs = ['N','NNE','NE','ENE','E','ESE','SE','SSE',
                 'S','SSW','SW','WSW','W','WNW','NW','NNW']
  return `${Math.round(deg)}° ${dirs[Math.round(deg / 22.5) % 16]}`
}

function fmtVrate(vr) {
  if (vr == null) return 'N/A'
  const arrow = vr > 0 ? '▲' : vr < 0 ? '▼' : '→'
  return `${arrow} ${Math.abs(Math.round(vr))} m/s`
}

// ── App ─────────────────────────────────────────────────────────────────────

export default function App() {
  const { flights, count, lastUpdate, status, countdown } = useFlightData()
  const isBooting = count === 0 && (status === 'CONNECTING' || status === 'RECONNECTING')
  const [search, setSearch]             = useState('')
  const [selectedIcao, setSelectedIcao] = useState(null)

  const filteredFlights = useMemo(() => {
    const q = search.trim().toLowerCase()
    if (!q) return flights
    return flights.filter(f =>
      f.icao24.toLowerCase().includes(q) ||
      f.callsign.toLowerCase().includes(q) ||
      f.origin_country.toLowerCase().includes(q)
    )
  }, [flights, search])

  const selectedFlight = useMemo(
    () => flights.find(f => f.icao24 === selectedIcao) ?? null,
    [flights, selectedIcao]
  )

  const statusCls = status === 'LIVE' ? 'live'
                  : status === 'ERROR' ? 'err'
                  : 'connecting'

  return (
    <div className="shell">
      {isBooting && <BootScreen status={status} countdown={countdown} />}

      {/* ── Header ──────────────────────────────────────────────── */}
      <header className="hdr">
        <span className="hdr-title">▶ GLOBAL FLIGHT MONITOR</span>
        <span className={`hdr-status ${statusCls}`}>
          <span className="dot" /> {status}
        </span>
        <span className="hdr-count">{count.toLocaleString()} AIRCRAFT</span>
        <span className="hdr-time">UPDATED {fmtTime(lastUpdate)}</span>
      </header>

      {/* ── Body ────────────────────────────────────────────────── */}
      <div className="body">

        {/* Sidebar */}
        <aside className="sidebar">

          <div className="sb-search">
            <span className="prompt">›</span>
            <input
              className="crt-input"
              type="text"
              placeholder="CALLSIGN / COUNTRY / ICAO24"
              value={search}
              onChange={e => setSearch(e.target.value)}
            />
          </div>

          <div className="sb-meta">
            SHOWING {filteredFlights.length} / {count}
          </div>

          <ul className="flist">
            {filteredFlights.slice(0, 300).map(f => (
              <li
                key={f.icao24}
                className={`fitem ${f.icao24 === selectedIcao ? 'sel' : ''}`}
                onClick={() => setSelectedIcao(
                  selectedIcao === f.icao24 ? null : f.icao24
                )}
              >
                <span className="fi-cs">{f.callsign || f.icao24}</span>
                <span className="fi-co">{countryFlag(f.origin_country)} {f.origin_country}</span>
                <span className="fi-al">
                  {f.baro_altitude != null
                    ? `${Math.round(f.baro_altitude / 100) * 100}m`
                    : '---'}
                </span>
              </li>
            ))}
          </ul>

          {/* Detail panel */}
          {selectedFlight && (
            <div className="detail">
              <div className="det-title">
                ■ {selectedFlight.callsign || selectedFlight.icao24}
              </div>
              <table className="det-tbl">
                <tbody>
                  <tr><td>ICAO24</td>   <td>{selectedFlight.icao24}</td></tr>
                  <tr><td>COUNTRY</td>  <td>{countryFlag(selectedFlight.origin_country)} {selectedFlight.origin_country}</td></tr>
                  <tr><td>SQUAWK</td>   <td>{selectedFlight.squawk ?? 'N/A'}</td></tr>
                  <tr><td>BARO ALT</td> <td>{fmtAlt(selectedFlight.baro_altitude)}</td></tr>
                  <tr><td>GEO ALT</td>  <td>{fmtAlt(selectedFlight.geo_altitude)}</td></tr>
                  <tr><td>SPEED</td>    <td>{fmtSpeed(selectedFlight.velocity)}</td></tr>
                  <tr><td>HEADING</td>  <td>{fmtHeading(selectedFlight.true_track)}</td></tr>
                  <tr><td>VRATE</td>    <td>{fmtVrate(selectedFlight.vertical_rate)}</td></tr>
                </tbody>
              </table>
            </div>
          )}
        </aside>

        {/* Map */}
        <main className="map-wrap">
          <FlightMap
            flights={filteredFlights}
            selectedIcao={selectedIcao}
            onSelect={setSelectedIcao}
          />
        </main>
      </div>

      {/* ── Footer ──────────────────────────────────────────────── */}
      <footer className="ftr">
        <span>POLL INTERVAL: 15s</span>
        <span>SOURCE: OPENSKY NETWORK</span>
        <span>TRANSPORT: WebSocket</span>
        <span>FLIGHT MONITOR v1.0</span>
      </footer>

    </div>
  )
}
