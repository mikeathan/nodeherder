<script setup lang="ts">
  /** Token-coloured weather condition glyph; decorative and consistent across platforms. */
  withDefaults(
    defineProps<{
      condition?: string;
      size?: 'xs' | 'sm' | 'md' | 'lg' | 'xl';
    }>(),
    { condition: 'unknown', size: 'md' }
  );
</script>

<template>
  <svg
    class="weather-icon"
    :class="`is-${size}`"
    viewBox="0 0 64 64"
    aria-hidden="true"
    focusable="false">
    <template v-if="condition === 'clear'">
      <g class="wi-sun-stroke">
        <path d="M32 7v7M32 50v7M7 32h7M50 32h7M14 14l5 5M45 45l5 5M50 14l-5 5M19 45l-5 5" />
      </g>
      <circle class="wi-sun" cx="32" cy="32" r="11" />
    </template>
    <template v-else-if="condition === 'partly_cloudy'">
      <g class="wi-sun-stroke is-thin">
        <path d="M23 8v5M9 23h5M13 12l4 4M34 12l-4 4M13 34l4-4" />
      </g>
      <circle class="wi-sun" cx="23" cy="23" r="8" />
      <path
        class="wi-cloud"
        d="M25 50a8 8 0 0 1-.6-16 12 12 0 0 1 22.6-2.5A9 9 0 0 1 46 50H25Z" />
    </template>
    <template v-else-if="condition === 'fog'">
      <path
        class="wi-cloud"
        d="M20 42a10.5 10.5 0 0 1-.7-21A15.5 15.5 0 0 1 49 22a10 10 0 0 1 1.5 20H20Z" />
      <g class="wi-water is-fog">
        <path d="M14 50h36M20 56h26M27 62h16" />
      </g>
    </template>
    <template v-else-if="condition === 'drizzle'">
      <path
        class="wi-cloud"
        d="M20 43a10.5 10.5 0 0 1-.7-21A15.5 15.5 0 0 1 49 23a10 10 0 0 1 1.5 20H20Z" />
      <g class="wi-water is-drizzle">
        <path d="M24 50l-1 4M33 50l-1 4M42 50l-1 4" />
      </g>
    </template>
    <template v-else-if="condition === 'rain'">
      <path
        class="wi-cloud"
        d="M20 42a10.5 10.5 0 0 1-.7-21A15.5 15.5 0 0 1 49 22a10 10 0 0 1 1.5 20H20Z" />
      <g class="wi-water">
        <path d="M24 49l-2 7M33 49l-2 7M42 49l-2 7" />
      </g>
    </template>
    <template v-else-if="condition === 'showers'">
      <g class="wi-sun-stroke is-shower">
        <path d="M27 9v4M12 25h4M15 14l3 3M39 14l-3 3" />
      </g>
      <circle class="wi-sun" cx="26" cy="24" r="6.5" />
      <path
        class="wi-cloud"
        d="M24 45a9 9 0 0 1-.7-18 13 13 0 0 1 24-2.5A8.5 8.5 0 0 1 46 45H24Z" />
      <g class="wi-water">
        <path d="M26 51l-1 5M35 51l-1 5M44 51l-1 5" />
      </g>
    </template>
    <template v-else-if="condition === 'snow'">
      <path
        class="wi-cloud"
        d="M20 43a10.5 10.5 0 0 1-.7-21A15.5 15.5 0 0 1 49 23a10 10 0 0 1 1.5 20H20Z" />
      <g class="wi-water is-snow">
        <path d="M25 49v9M21 53h8M22.2 50.2l5.6 5.6M27.8 50.2l-5.6 5.6" />
        <path d="M40 49v9M36 53h8M37.2 50.2l5.6 5.6M42.8 50.2l-5.6 5.6" />
      </g>
    </template>
    <template v-else-if="condition === 'thunderstorm'">
      <path
        class="wi-cloud"
        d="M20 40a10.5 10.5 0 0 1-.7-21A15.5 15.5 0 0 1 49 20a10 10 0 0 1 1.5 20H20Z" />
      <path class="wi-bolt" d="M33 42 25 53h6l-2 8 10-13h-6l4-6Z" />
      <g class="wi-water">
        <path d="M20 49l-2 6M47 48l-2 6" />
      </g>
    </template>
    <template v-else>
      <path
        class="wi-cloud"
        d="M20 48a10.5 10.5 0 0 1-.7-21A15.5 15.5 0 0 1 49 28a10 10 0 0 1 1.5 20H20Z" />
    </template>
  </svg>
</template>

<style scoped>
  .weather-icon {
    display: block;
    flex: none;
    width: 2.25rem;
    height: 2.25rem;
    overflow: visible;
  }
  .weather-icon.is-xs {
    width: 1.1rem;
    height: 1.1rem;
  }
  .weather-icon.is-sm {
    width: 1.65rem;
    height: 1.65rem;
  }
  .weather-icon.is-lg {
    width: 3.2rem;
    height: 3.2rem;
  }
  .weather-icon.is-xl {
    width: 4.5rem;
    height: 4.5rem;
  }
  .wi-sun {
    fill: var(--nh-weather-sun);
  }
  .wi-sun-stroke {
    fill: none;
    stroke: var(--nh-weather-sun);
    stroke-width: 3.4;
    stroke-linecap: round;
  }
  .wi-sun-stroke.is-thin {
    stroke-width: 3;
  }
  .wi-sun-stroke.is-shower {
    stroke-width: 2.8;
  }
  .wi-cloud {
    fill: var(--nh-weather-cloud);
    stroke: var(--nh-weather-cloud-stroke);
    stroke-width: 2.4;
    stroke-linejoin: round;
  }
  .wi-water {
    fill: none;
    stroke: var(--nh-weather-water);
    stroke-width: 2.7;
    stroke-linecap: round;
  }
  .wi-water.is-drizzle {
    stroke-width: 2.6;
  }
  .wi-water.is-snow {
    stroke-width: 2.4;
  }
  .wi-water.is-fog {
    stroke: var(--nh-weather-cloud-stroke);
    stroke-width: 2.6;
  }
  .wi-bolt {
    fill: var(--nh-weather-bolt);
  }
</style>
