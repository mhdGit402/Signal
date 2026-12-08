/** @type {import('tailwindcss').Config} */
export default {
  darkMode: 'class',
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      fontFamily: {
        sans: ['Inter', 'ui-sans-serif', 'system-ui', 'sans-serif'],
        mono: ['JetBrains Mono', 'ui-monospace', 'SFMono-Regular', 'monospace'],
      },
      colors: {
        base: {
          950: '#070b12',
          900: '#0b1220',
          850: '#0f1828',
          800: '#131f33',
          700: '#1c2c46',
          600: '#2a3e5c',
        },
        accent: {
          400: '#38e8b0',
          500: '#14cf98',
          600: '#0aa77a',
        },
        bull: '#26c281',
        bear: '#f2545b',
        warn: '#f0b429',
        info: '#5b9cf5',
      },
      boxShadow: {
        panel: '0 1px 0 rgba(255,255,255,0.03) inset, 0 18px 60px -30px rgba(0,0,0,0.9)',
      },
      keyframes: {
        pulseSoft: {
          '0%, 100%': { opacity: '1' },
          '50%': { opacity: '0.45' },
        },
      },
      animation: {
        pulseSoft: 'pulseSoft 1.6s ease-in-out infinite',
      },
    },
  },
  plugins: [],
}
