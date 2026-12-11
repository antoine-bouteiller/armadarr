<script lang="ts">
  import Users from '@/features/users/users.svelte'
  import { requestAdminClient } from '@/lib/client/api'
</script>

<Users client={requestAdminClient} />
