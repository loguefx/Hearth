/// <reference types="svelte" />
/// <reference types="vite/client" />

declare module 'svelte/elements' {
  export interface HTMLAttributes<T> {
    onlongpress?: ((e: CustomEvent) => void) | null;
  }
}
export {};
