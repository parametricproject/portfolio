<script lang="ts">
  import licenseText from '../../LICENSE?raw'
</script>

<details class="application-information">
  <summary>Licensing and operating guidance</summary>
  <p>Portfolio’s owner-controlled Primary Instance code is licensed under the Apache License, Version 2.0. Third-party components retain their own licenses.</p>
  <details>
    <summary>Apache License, Version 2.0</summary>
    <textarea aria-label="Complete Apache License, Version 2.0" readonly value={licenseText}></textarea>
  </details>
  <p><a href="/assets/licenses.md" target="_blank" rel="noopener noreferrer">Bundled frontend license notices</a></p>
  <h3>Operating guidance</h3>
  <ul>
    <li>Use the same Primary Instance from each browser to work with the same committed profile data.</li>
    <li>Apply or save edits before closing the tab. Export committed profiles from Data Management → Backup and recovery.</li>
    <li>Keep backup archives in private storage. They contain unencrypted profile data.</li>
    <li>Use Portfolio for ordinary project information. Keep passwords, payment details, and sensitive records in storage designed for them.</li>
  </ul>
</details>

<style>
  summary { cursor: pointer; }
  h3 { margin-bottom: .35rem; }
  ul { margin-top: 0; padding-left: 1.25rem; }
  textarea { display: block; width: 100%; height: 16rem; max-height: 38vh; margin-top: .45rem; padding: .5rem; color: inherit; background: var(--paper); border: 1px solid var(--line); font: .875rem/1.5 monospace; }
</style>
