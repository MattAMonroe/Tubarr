/** @type {import('tailwindcss').Config} */
export default {
  darkMode: 'class',
  content: ['./index.html', './src/**/*.{js,jsx}'],
  theme: {
    extend: {
      // Semantic palette backed by CSS variables so .dark can invert
      // cream/ink/paper without touching component classes.
      colors: {
        cream: 'rgb(var(--c-cream) / <alpha-value>)',
        paper: 'rgb(var(--c-paper) / <alpha-value>)',
        ink: 'rgb(var(--c-ink) / <alpha-value>)',
        red: 'rgb(var(--c-red) / <alpha-value>)',
        smoke: 'rgb(var(--c-smoke) / <alpha-value>)',
      },
      fontFamily: {
        sans: [
          '"Helvetica Neue"',
          'Helvetica',
          'Arial',
          'ui-sans-serif',
          'system-ui',
          'sans-serif',
        ],
      },
      boxShadow: {
        brut: '6px 6px 0 0 rgb(var(--brut-shadow))',
        'brut-sm': '3px 3px 0 0 rgb(var(--brut-shadow))',
        'brut-red': '6px 6px 0 0 rgb(var(--c-red))',
      },
      letterSpacing: {
        tightest: '-0.04em',
        caps: '0.2em',
      },
    },
  },
  plugins: [],
};