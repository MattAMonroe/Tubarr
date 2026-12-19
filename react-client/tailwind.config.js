/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{js,jsx}'],
  theme: {
    extend: {
      colors: {
        cream: '#F4EFE4',
        paper: '#FBF8F1',
        ink: '#16130F',
        red: '#D93A2B',
        smoke: '#8B8578',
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
        brut: '6px 6px 0 0 #16130F',
        'brut-sm': '3px 3px 0 0 #16130F',
        'brut-red': '6px 6px 0 0 #D93A2B',
      },
      letterSpacing: {
        tightest: '-0.04em',
        caps: '0.2em',
      },
    },
  },
  plugins: [],
};
