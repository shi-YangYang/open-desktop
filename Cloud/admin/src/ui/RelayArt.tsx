// The two screens share the same wallpaper through the stacked relay.
export function RelayArt() {
  return (
    <svg className="relay-art" viewBox="0 0 540 390" role="img" aria-label="电脑和手机通过中转服务连接">
      <defs>
        <linearGradient id="display" x2="1" y2="1">
          <stop stopColor="#86caff" /><stop offset=".5" stopColor="#346fe3" /><stop offset="1" stopColor="#173585" />
        </linearGradient>
        <linearGradient id="wave" x2=".6" y2="1">
          <stop stopColor="#bafaff" /><stop offset=".7" stopColor="#59e9e1" /><stop offset="1" stopColor="#15afa8" />
        </linearGradient>
        <linearGradient id="frame" x1="0" x2="1" y2="1">
          <stop stopColor="#ddf5ff" /><stop offset=".45" stopColor="#7593c6" /><stop offset="1" stopColor="#4e6599" />
        </linearGradient>
        <linearGradient id="relay" x2="1" y2=".2">
          <stop stopColor="#3464b8" /><stop offset=".5" stopColor="#163b8a" />
          <stop offset=".51" stopColor="#237ba5" /><stop offset="1" stopColor="#159eae" />
        </linearGradient>
        <linearGradient id="top" x2=".8" y2=".7">
          <stop stopColor="#9affed" /><stop offset="1" stopColor="#16b9c7" />
        </linearGradient>
        <radialGradient id="halo">
          <stop stopColor="#3df3d8" stopOpacity=".52" /><stop offset="1" stopColor="#32e9dd" stopOpacity="0" />
        </radialGradient>
        <pattern id="mesh" width="64" height="32" patternUnits="userSpaceOnUse">
          <path d="m0 16 32-16 32 16-32 16Z" stroke="#bdeaff" strokeOpacity=".11" fill="none" />
          <circle cy="16" r="1.8" fill="#bdeaff" fillOpacity=".3" />
        </pattern>
        <radialGradient id="fade">
          <stop offset=".3" stopColor="white" /><stop offset="1" stopColor="black" />
        </radialGradient>
        <mask id="bounds"><rect width="540" height="390" fill="url(#fade)" /></mask>
        <clipPath id="monitor"><rect width="181" height="117" rx="6" /></clipPath>
        <clipPath id="phone"><rect width="74" height="151" rx="12" /></clipPath>
        <g id="wallpaper">
          <rect width="181" height="117" fill="url(#display)" />
          <path fill="#95ecff" opacity=".38" d="M-8 6C35 0 40 50 78 38s64-55 108-18V-5H-8Z" />
          <path fill="#273dcc" d="M-9 100C63 98 69 0 203 43v90H-9Z" />
          <path fill="url(#wave)" d="M-5 32c60-7 49 56 109 33s47-49 88-47v100H-5Z" />
          <path fill="#1f79bf" d="M-5 59c39-24 87 46 126 24s53-43 71-36v71H-5Z" />
          <path fill="#163779" opacity=".72" d="M-5 94c45-34 103 22 148 1s32-25 62-22v54H-5Z" />
        </g>
        <g id="layer" strokeWidth="1.2" strokeLinejoin="round">
          <path d="M-53 0v14Q-53 17-49 19L-6 41Q0 44 6 41L49 19Q53 17 53 14V0" fill="url(#relay)" stroke="#7bb7f0" />
          <path d="M-50-4-6-26Q0-29 6-26L50-4Q57 0 50 4L6 26Q0 29-6 26L-50 4Q-57 0-50-4Z" fill="#234a87" stroke="#95d5f7" />
          <path d="m-42 13 13 6.5" stroke="#a6efff" strokeWidth="2.6" strokeLinecap="round" />
          <circle cx="42" cy="13.5" r="2.3" fill="#97ffe7" />
        </g>
      </defs>

      <rect width="540" height="390" fill="url(#mesh)" mask="url(#bounds)" />
      <ellipse cx="275" cy="276" rx="157" ry="79" fill="url(#halo)" />
      <g stroke="#6cb9ef" fill="none">
        <path opacity=".36" d="M174 167 294 107Q307 101 320 108L472 184M56 240l186 93q13 7 26 1l210-105" />
        <path opacity=".6" strokeDasharray="4 6" d="M105 180 291 87Q304 80 317 87L509 183M12 239l227 113q15 8 30 0l244-122" />
        <path stroke="#9fd9ff" strokeWidth="2" d="m128 222 103 52 45-22" />
        <path stroke="#57eed0" strokeWidth="2" d="m297 259 51 25 94-47" />
      </g>
      <g fill="#8bd6ff">
        <circle cx="194" cy="255" r="4" /><circle cx="252" cy="128" r="3" />
        <circle cx="354" cy="105" r="3" /><circle cx="269" cy="352" r="2.5" />
      </g>
      <g fill="#64ffe3">
        <circle cx="376" cy="270" r="4" /><circle cx="416" cy="250" r="3" />
        <circle cx="340" cy="298" r="3" />
      </g>

      <path d="m62 216 61-30 132 66-61 30Z" fill="#051639" opacity=".44" />
      <path d="m93 210 58 29 37-19-58-29Z" fill="#4e6f9f" />
      <path d="m93 206 58 29 37-19-58-29Z" fill="url(#frame)" stroke="#b1cced" />
      <path d="M122 206q6-6 6-17v-14l34 17v15q0 8-5 16Z" fill="url(#frame)" />
      <g transform="matrix(.94 .4 0 1 61 28)">
        <rect x="-3" y="-12" width="200" height="144" rx="12" fill="url(#frame)" stroke="#d6eaff" />
        <rect x="-9" y="-9" width="199" height="144" rx="12" fill="#152d55" stroke="#a0bbed" strokeWidth="2" />
        <g clipPath="url(#monitor)"><use href="#wallpaper" /></g>
        <circle cx="90.5" cy="126" r="2.5" fill="#66edde" />
        <path d="m112 38 6 30 6-9 9 9 5-5-9-9 10-4Z" stroke="#294f94" strokeLinejoin="round" strokeWidth="1.4" fill="white" />
      </g>
      <g transform="matrix(.93 .46 -.94 .45 80 223)">
        <rect width="110" height="30" rx="4" fill="#708bc5" />
        <rect y="-4" width="110" height="30" rx="4" fill="#d2e6ff" />
        <path d="M6 2h98M6 9h98M6 16h98" stroke="#5f85bd" strokeWidth="4" strokeDasharray="6 2" />
        <path d="M33 22h42" stroke="#5f85bd" strokeWidth="3" />
      </g>

      <path d="m378 227 34 18 82-42-33-17Z" fill="#071d38" opacity=".64" />
      <g transform="matrix(.94 -.42 0 1 405 85)">
        <rect x="-14" y="-11" width="89" height="169" rx="17" fill="url(#frame)" stroke="#cceefc" />
        <rect x="-7" y="-8" width="88" height="168" rx="17" fill="#123158" stroke="#aac7ed" strokeWidth="2" />
        <g clipPath="url(#phone)"><use href="#wallpaper" transform="scale(.89 1.31) translate(-72 0)" /></g>
        <rect x="24" y="4" width="26" height="7" rx="3.5" fill="#152d55" />
        <rect x="22" y="143" width="30" height="3" rx="1.5" fill="#dafdff" />
      </g>

      <g transform="translate(284 206)">
        <use href="#layer" y="44" /><use href="#layer" y="22" /><use href="#layer" />
        <path d="M-50-4-6-26Q0-29 6-26L50-4Q57 0 50 4L6 26Q0 29-6 26L-50 4Q-57 0-50-4Z" fill="url(#top)" stroke="#9affec" strokeWidth="2" />
        <path d="m7-17-30 18h21l-9 14L23-4H1Z" fill="white" />
      </g>
    </svg>
  )
}
