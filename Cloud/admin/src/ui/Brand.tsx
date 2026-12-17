export function Brand() {
  return (
    <div className="brand">
      <svg viewBox="0 0 40 40" fill="none" aria-hidden>
        <defs>
          <linearGradient id="brand-fill" x1="0" y1="0" x2="1" y2="1">
            <stop stopColor="#10c1b1" /><stop offset="1" stopColor="#007683" />
          </linearGradient>
        </defs>
        <rect width="40" height="40" rx="12" fill="url(#brand-fill)" />
        <path d="M22 6 8.8 22.2h10L16 34l15-17.3h-10L24 6Z" fill="white" />
        <path d="m9 22 11.9-5.3h10L19 22Z" fill="#b9f9ea" />
      </svg>
      spark-sharkode
    </div>
  )
}
