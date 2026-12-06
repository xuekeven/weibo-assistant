<script setup lang="ts">
import { ArrowDownOutlined } from '@ant-design/icons-vue'

defineProps<{ label: string }>()
defineEmits<{ click: [] }>()
</script>

<template>
  <button class="jump-bottom" type="button" @click="$emit('click')">
    <span>{{ label }}</span>
    <ArrowDownOutlined class="jump-bottom-icon" aria-hidden="true" />
  </button>
</template>
