import React, { useEffect, useRef, useCallback } from 'react'
import { MapContainer, TileLayer, useMap, useMapEvents } from 'react-leaflet'

const TILE_URL  = 'https://{s}.basemaps.cartocdn.com/dark_all/{z}/{x}/{y}{r}.png'
const TILE_ATTR = '&copy; <a href="https://www.openstreetmap.org/copyright">OSM</a> &copy; <a href="https://carto.com/">CARTO</a>'

const PLANE_SIZE   = 7
const CLICK_RADIUS = 14
const TRAIL_MAX    = 12   // max positions kept per flight
const TRAIL_COLOR  = '0,255,65'  // rgb components for the trail

// Draw a single plane. shadowBlur is only applied for the selected plane —
// Gaussian blur on every plane was the main perf killer.
function drawPlane(ctx, x, y, heading, isSelected) {
  const rad   = ((heading ?? 0) * Math.PI) / 180
  const sz    = isSelected ? PLANE_SIZE * 1.5 : PLANE_SIZE
  const color = isSelected ? '#ffffff' : '#00ff41'

  ctx.save()
  ctx.translate(x, y)
  ctx.rotate(rad)

  if (isSelected) {
    ctx.shadowBlur  = 14
    ctx.shadowColor = '#ffffff'
  }

  ctx.fillStyle = color
  ctx.beginPath()
  ctx.moveTo(0,           -sz)
  ctx.lineTo( sz * 0.6,   sz * 0.8)
  ctx.lineTo(0,           sz * 0.3)
  ctx.lineTo(-sz * 0.6,   sz * 0.8)
  ctx.closePath()
  ctx.fill()

  ctx.restore()
}

// Draw fading trail segments for one flight.
// Segments go from oldest→newest; opacity increases toward the plane.
function drawTrail(ctx, points, map, isSelected) {
  if (points.length < 2) return

  const color = isSelected ? '255,255,255' : TRAIL_COLOR
  const maxAlpha = isSelected ? 0.7 : 0.45

  for (let i = 1; i < points.length; i++) {
    const p1 = map.latLngToContainerPoint([points[i - 1].lat, points[i - 1].lng])
    const p2 = map.latLngToContainerPoint([points[i].lat,     points[i].lng])

    // alpha ramps from near-0 at the oldest gap to maxAlpha at the newest
    const alpha = (i / (points.length - 1)) * maxAlpha

    ctx.beginPath()
    ctx.strokeStyle = `rgba(${color},${alpha.toFixed(2)})`
    ctx.lineWidth   = isSelected ? 1.5 : 1
    ctx.moveTo(p1.x, p1.y)
    ctx.lineTo(p2.x, p2.y)
    ctx.stroke()
  }
}

function CanvasFlightLayer({ flights, selectedIcao, onSelect }) {
  const map         = useMap()
  const canvasRef   = useRef(null)
  const rafRef      = useRef(null)
  const flightsRef  = useRef(flights)
  const selectedRef = useRef(selectedIcao)
  // icao24 → [{lat, lng}, ...] (oldest first)
  const trailsRef   = useRef(new Map())

  useEffect(() => { flightsRef.current  = flights     }, [flights])
  useEffect(() => { selectedRef.current = selectedIcao }, [selectedIcao])

  // Update trail history whenever flights data changes
  useEffect(() => {
    const trails = trailsRef.current
    const active = new Set()

    for (const f of flights) {
      if (f.latitude == null || f.longitude == null) continue
      active.add(f.icao24)

      const prev = trails.get(f.icao24) ?? []
      const last = prev[prev.length - 1]

      // Skip duplicate position (flight hasn't moved since last poll)
      if (last && last.lat === f.latitude && last.lng === f.longitude) continue

      const next = [...prev, { lat: f.latitude, lng: f.longitude }]
      if (next.length > TRAIL_MAX) next.shift()
      trails.set(f.icao24, next)
    }

    // Prune trails for flights no longer in the dataset
    for (const icao of trails.keys()) {
      if (!active.has(icao)) trails.delete(icao)
    }
  }, [flights])

  // Resize the canvas backing store. Only called on mount + map resize —
  // NOT on every pan/zoom. Resizing canvas.width/height reallocates the
  // GPU buffer which is expensive if done per-frame.
  const resizeCanvas = useCallback(() => {
    const canvas = canvasRef.current
    if (!canvas) return
    const dpr  = window.devicePixelRatio || 1
    const size = map.getSize()
    canvas.width  = size.x * dpr
    canvas.height = size.y * dpr
  }, [map])

  // Draw all visible planes + trails. Uses RAF so rapid `move` events collapse
  // into one draw per display frame rather than one per event.
  const draw = useCallback(() => {
    if (rafRef.current) cancelAnimationFrame(rafRef.current)

    rafRef.current = requestAnimationFrame(() => {
      const canvas = canvasRef.current
      if (!canvas) return

      const dpr    = window.devicePixelRatio || 1
      const size   = map.getSize()
      const ctx    = canvas.getContext('2d')
      const trails = trailsRef.current

      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
      ctx.clearRect(0, 0, size.x, size.y)

      const margin = PLANE_SIZE * 2

      // Two-pass render: trails first (below planes), then plane icons on top.
      // This avoids trails rendering over plane icons of other flights.

      // Pass 1 — trails
      for (const f of flightsRef.current) {
        if (f.latitude == null || f.longitude == null) continue
        const p = map.latLngToContainerPoint([f.latitude, f.longitude])
        if (p.x < -margin || p.x > size.x + margin ||
            p.y < -margin || p.y > size.y + margin) continue

        const pts = trails.get(f.icao24)
        if (pts && pts.length > 1) {
          drawTrail(ctx, pts, map, f.icao24 === selectedRef.current)
        }
      }

      // Pass 2 — plane icons
      for (const f of flightsRef.current) {
        if (f.latitude == null || f.longitude == null) continue
        const p = map.latLngToContainerPoint([f.latitude, f.longitude])
        if (p.x < -margin || p.x > size.x + margin ||
            p.y < -margin || p.y > size.y + margin) continue

        drawPlane(ctx, p.x, p.y, f.true_track, f.icao24 === selectedRef.current)
      }
    })
  }, [map])

  // Mount canvas once
  useEffect(() => {
    const container = map.getContainer()
    const canvas    = document.createElement('canvas')
    canvas.style.cssText = [
      'position:absolute', 'top:0', 'left:0',
      'width:100%', 'height:100%',
      'z-index:650',
      'pointer-events:none',
    ].join(';')
    container.appendChild(canvas)
    canvasRef.current = canvas

    resizeCanvas()
    draw()

    return () => {
      if (rafRef.current) cancelAnimationFrame(rafRef.current)
      canvas.remove()
    }
  }, [map, resizeCanvas, draw])

  // Redraw when data changes
  useEffect(() => { draw() }, [flights, selectedIcao, draw])

  // Resize backing store only on actual container resize, redraw on move/zoom
  useMapEvents({ move: draw, zoom: draw, resize: resizeCanvas })

  // Click hit-test
  useMapEvents({
    click(e) {
      const cp    = map.latLngToContainerPoint(e.latlng)
      let closest = null
      let minDist = CLICK_RADIUS

      for (const f of flightsRef.current) {
        if (f.latitude == null || f.longitude == null) continue
        const p  = map.latLngToContainerPoint([f.latitude, f.longitude])
        const dx = p.x - cp.x
        const dy = p.y - cp.y
        const d  = Math.sqrt(dx * dx + dy * dy)
        if (d < minDist) { minDist = d; closest = f }
      }

      onSelect(closest
        ? (closest.icao24 === selectedRef.current ? null : closest.icao24)
        : null)
    },
  })

  return null
}

export default function FlightMap({ flights, selectedIcao, onSelect }) {
  return (
    <MapContainer
      center={[20, 10]}
      zoom={3}
      style={{ height: '100%', width: '100%' }}
      zoomControl={true}
      worldCopyJump={true}
    >
      <TileLayer url={TILE_URL} attribution={TILE_ATTR} maxZoom={19} subdomains="abcd" />
      <CanvasFlightLayer
        flights={flights}
        selectedIcao={selectedIcao}
        onSelect={onSelect}
      />
    </MapContainer>
  )
}
